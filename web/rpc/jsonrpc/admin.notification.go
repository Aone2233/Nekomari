package jsonrpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Aone2233/nekomari/database"
	"github.com/Aone2233/nekomari/database/auditlog"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/database/models/messageEvent"
	"github.com/Aone2233/nekomari/database/notification"
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/Aone2233/nekomari/pkg/metric"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/Aone2233/nekomari/utils/messageSender"
	"github.com/Aone2233/nekomari/utils/notifier"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// admin.notification.go
// 通知相关 RPC2 方法（admin 命名空间）：负载告警、离线通知。

func init() {
	reg("listNotificationChannels", adminListNotificationChannels, "List plugin notification channels")
	reg("listPluginNotificationChoices", adminListPluginNotificationChoices, "List plugin notification choices")
	reg("getNotificationChannelConfiguration", adminGetNotificationChannelConfiguration, "Get notification channel configuration")
	reg("setNotificationChannelConfiguration", adminSetNotificationChannelConfiguration, "Set notification channel configuration")
	// load notifications
	reg("addLoadNotification", adminAddLoadNotification, "Create a load notification")
	reg("deleteLoadNotification", adminDeleteLoadNotification, "Delete load notifications by ids")
	reg("editLoadNotification", adminEditLoadNotification, "Edit load notifications")
	reg("getAllLoadNotifications", adminGetAllLoadNotifications, "List all load notifications")
	reg("previewLoadNotification", adminPreviewLoadNotification, "Preview a saved load rule without sending")
	reg("testLoadNotification", adminTestLoadNotification, "Send one bounded test notification for a saved load rule")
	// offline notifications
	reg("listOfflineNotifications", adminListOfflineNotifications, "List offline notifications")
	reg("editOfflineNotification", adminEditOfflineNotification, "Edit offline notifications")
	reg("enableOfflineNotification", adminEnableOfflineNotification, "Enable offline notifications for clients")
	reg("disableOfflineNotification", adminDisableOfflineNotification, "Disable offline notifications for clients")
	// send notification
	reg("sendNotification", adminSendNotification, "Send a notification")
}

func adminListNotificationChannels(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	return messageSender.ListNotificationChannels(), nil
}

func adminListPluginNotificationChoices(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	type choice struct {
		models.Configuration
		RunHTML bool `json:"run_html"` // whether the text of the form may run script
	}
	choices := map[string]choice{}
	for id, configuration := range messageSender.PluginChannelChoices() {
		short, _, _ := strings.Cut(strings.TrimPrefix(id, "plugin:"), ":")
		choices[id] = choice{configuration, plugin.PagesMayRun(short)}
	}
	return choices, nil
}

func adminGetNotificationChannelConfiguration(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ID string `json:"id"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request", nil)
	}
	cfg, values, exists, err := messageSender.GetNotificationChannelConfiguration(params.ID)
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to load notification channel configuration", nil)
	}
	if !exists {
		return nil, rpc.MakeError(rpc.NotFound, "Notification channel not found", nil)
	}
	return map[string]any{"configuration": cfg, "data": values}, nil
}

func adminSetNotificationChannelConfiguration(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ID   string         `json:"id"`
		Data map[string]any `json:"data"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request", nil)
	}
	selectionID, exists := messageSender.ChannelSelectionID(params.ID)
	if !exists {
		return nil, rpc.MakeError(rpc.NotFound, "Notification channel not found", nil)
	}
	if params.Data == nil {
		params.Data = map[string]any{}
	}
	raw, err := json.Marshal(params.Data)
	if err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid configuration", nil)
	}
	if err := database.SaveMessageSenderConfig(&models.MessageSenderProvider{Name: selectionID, Addition: string(raw)}); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to save notification configuration", nil)
	}
	// These values include an SMTP password or a bot token, so changing them can
	// redirect alerts to somewhere the operator did not choose — worth a line, and
	// deliberately without the values.
	actor, ip := auditActor(ctx)
	auditlog.Log(ip, actor, "set notification channel configuration:"+params.ID, "warn")
	return nil, nil
}

// One preview at a time, with no queue: repeated clicks must not compete with
// scheduled monitoring or accumulate expensive historical queries.
var loadPreviewSlot = make(chan struct{}, 1)

// testSendGate allows one rule test-send per cooldown, fleet-wide. It exists so the
// button cannot turn the notification channel into a repeat-trigger, and it is
// deliberately separate from the rule's own last_notified cooldown: a channel test
// must not consume or suppress the rule's real alert cadence.
var testSendGate = struct {
	sync.Mutex
	last       time.Time
	cooldown   time.Duration
	lastCalled bool
}{cooldown: time.Minute}

func adminTestLoadNotification(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ID uint `json:"id"`
	}
	if err := req.BindParams(&params); err != nil || params.ID == 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "A saved rule id is required", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	db := dbcore.GetDBInstance()
	if db == nil {
		return nil, rpc.MakeError(rpc.Unavailable, "Database unavailable", nil)
	}
	var rule models.LoadNotification
	if err := db.WithContext(ctx).First(&rule, params.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, rpc.MakeError(rpc.NotFound, "Rule not found", nil)
		}
		return nil, rpc.MakeError(rpc.InternalError, "Unable to read rule", nil)
	}
	now := time.Now().UTC()
	testSendGate.Lock()
	if testSendGate.lastCalled && now.Sub(testSendGate.last) < testSendGate.cooldown {
		retryAfter := testSendGate.cooldown - now.Sub(testSendGate.last)
		testSendGate.Unlock()
		return nil, rpc.MakeError(rpc.Unavailable, fmt.Sprintf("Test sends are rate-limited; retry in %s", retryAfter.Round(time.Second)), nil)
	}
	testSendGate.last = now
	testSendGate.lastCalled = true
	testSendGate.Unlock()

	// One real send through the configured channel, labelled so a recipient can tell
	// it apart from a genuine alert. Deliberately no clients: the channel test targets
	// the configured default recipient, like the notification-settings test button.
	if err := messageSender.SendNotification(models.EventMessage{
		Event:   messageevent.Alert,
		Time:    now,
		Emoji:   "🧪",
		Message: fmt.Sprintf("[TEST] %s", rule.Name),
	}); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to send test notification: "+err.Error(), nil)
	}
	return map[string]any{"id": rule.Id, "name": rule.Name, "sent_at": now}, nil
}

func adminPreviewLoadNotification(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ID uint `json:"id"`
	}
	if err := req.BindParams(&params); err != nil || params.ID == 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "A saved rule id is required", nil)
	}
	select {
	case loadPreviewSlot <- struct{}{}:
		defer func() { <-loadPreviewSlot }()
	default:
		return nil, rpc.MakeError(rpc.Unavailable, "Another rule preview is running", nil)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ctx = metric.WithReadBudgetBytes(ctx, maxMetricTotalPoints, maxMetricTotalBytes)
	db := dbcore.GetDBInstance()
	if db == nil {
		return nil, rpc.MakeError(rpc.Unavailable, "Database unavailable", nil)
	}
	var rule models.LoadNotification
	if err := db.WithContext(ctx).First(&rule, params.ID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, rpc.MakeError(rpc.NotFound, "Rule not found", nil)
		}
		return nil, rpc.MakeError(rpc.InternalError, "Unable to read rule", nil)
	}
	result, err := notifier.PreviewLoadNotification(ctx, rule, time.Now())
	if errors.Is(err, notifier.ErrPreviewLimit) {
		return nil, rpc.MakeError(rpc.InvalidParams, "Rule exceeds preview limits (50 targets, 31 baseline days)", nil)
	}
	if err != nil {
		return nil, rpc.MakeError(rpc.Unavailable, "Unable to preview this rule", nil)
	}
	return result, nil
}

// adminSendNotification 发送一条通知。仅供外部（插件/脚本）通过 RPC 调用，
// 内部通知逻辑（notifier/renewal/session 等）直接调用 messageSender.SendNotification。
func adminSendNotification(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Event models.EventMessage `json:"event"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request data: "+err.Error(), nil)
	}
	if fmt.Sprint(params.Event.Event) == "" {
		return nil, rpc.MakeError(rpc.InvalidParams, "event is required", nil)
	}
	if err := messageSender.SendNotification(params.Event); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to send notification: "+err.Error(), nil)
	}
	return nil, nil
}

// reg 是 admin 命名空间方法的注册便捷封装。
func reg(name string, h rpc.Handler, summary string) {
	RegisterWithGroupAndMeta(name, rpc.RoleAdmin, h, &rpc.MethodMeta{Name: "admin:" + name, Summary: summary})
}

func adminAddLoadNotification(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Clients      []string `json:"clients"`
		Name         string   `json:"name"`
		Metric       string   `json:"metric"`
		Threshold    *float32 `json:"threshold"`
		Ratio        float32  `json:"ratio"`
		Interval     int      `json:"interval"`
		Mode         string   `json:"mode"`
		BaselineDays int      `json:"baseline_days"`
		Multiplier   float32  `json:"multiplier"`
		// Tasks 仅 ping 指标需要：要盯的延迟监测任务 id 列表。
		Tasks []string `json:"tasks"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request data", nil)
	}
	if params.Mode == "" {
		params.Mode = models.LoadThresholdModeFixed
	}
	if params.Mode != models.LoadThresholdModeFixed && params.Mode != models.LoadThresholdModeBaseline {
		return nil, rpc.MakeError(rpc.InvalidParams, "mode must be 'fixed' or 'baseline'", nil)
	}
	// ping 指标必须有目标任务，否则规则无从求值。
	if notifier.IsPingAlertMetric(params.Metric) && len(params.Tasks) == 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "tasks are required for ping metrics", nil)
	}
	// 基线模式下 threshold 是【下限】，允许为 0；固定模式下必须给出阈值。
	thresholdRequired := params.Mode == models.LoadThresholdModeFixed
	pingMode := notifier.IsPingAlertMetric(params.Metric)

	// ping 指标的「对象」是任务，服务器由任务自身推导，因此不要求选客户端；
	// 主机指标反过来，必须选客户端。Ratio 只被主机指标使用。
	if params.Metric == "" || params.Interval == 0 || (thresholdRequired && (params.Threshold == nil || *params.Threshold == 0)) {
		return nil, rpc.MakeError(rpc.InvalidParams, "metric and interval are required (threshold is required in fixed mode)", nil)
	}
	if !pingMode && len(params.Clients) == 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "clients are required for host metrics", nil)
	}
	if params.Interval > 4*60 || params.Interval <= 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "Interval must be between 1 and 240 minutes", nil)
	}
	// Ratio 只对主机指标有意义；ping 用整窗聚合值直接比阈值。
	if !pingMode && (params.Ratio <= 0 || params.Ratio > 1) {
		return nil, rpc.MakeError(rpc.InvalidParams, "Ratio must be between 0 and 1", nil)
	}
	// Before zero floors were persisted, an omitted baseline threshold acquired
	// the model default. Preserve that behavior for existing API clients.
	threshold := float32(80)
	if params.Threshold != nil {
		threshold = *params.Threshold
	}
	taskID, err := notification.AddLoadNotification(params.Clients, params.Name, params.Metric, threshold, params.Ratio, params.Interval,
		params.Mode, params.BaselineDays, params.Multiplier, params.Tasks)
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return map[string]any{"task_id": taskID}, nil
}

func adminDeleteLoadNotification(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		ID []uint `json:"id"`
	}
	req.BindParams(&params)
	if len(params.ID) == 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "id is required", nil)
	}
	if err := notification.DeleteLoadNotification(params.ID); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return nil, nil
}

func adminEditLoadNotification(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var params struct {
		Notifications []*notification.LoadNotificationEdit `json:"notifications"`
	}
	if err := req.BindParams(&params); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request data", nil)
	}
	if err := notification.EditLoadNotification(params.Notifications); err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return nil, nil
}

func adminGetAllLoadNotifications(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	list, err := notification.GetAllLoadNotifications()
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, err.Error(), nil)
	}
	return list, nil
}

func adminListOfflineNotifications(_ context.Context, _ *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var notifications []models.OfflineNotification
	if err := dbcore.GetDBInstance().Model(&models.OfflineNotification{}).Find(&notifications).Error; err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to list offline notifications: "+err.Error(), nil)
	}
	return notifications, nil
}

func adminEditOfflineNotification(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	var notifications []models.OfflineNotification
	if err := req.BindParams(&notifications); err != nil {
		return nil, rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}
	if len(notifications) == 0 {
		return nil, rpc.MakeError(rpc.InvalidParams, "At least one notification is required", nil)
	}
	for _, noti := range notifications {
		if noti.Client == "" {
			return nil, rpc.MakeError(rpc.InvalidParams, "Client UUID cannot be empty", nil)
		}
		if noti.GracePeriod <= 0 {
			return nil, rpc.MakeError(rpc.InvalidParams, "GracePeriod must be a positive integer", nil)
		}
	}
	err := dbcore.GetDBInstance().Model(&models.OfflineNotification{}).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "client"}},
			DoUpdates: clause.AssignmentColumns([]string{"enable", "grace_period"}),
		}).
		Select("*").Create(notifications).Error
	if err != nil {
		return nil, rpc.MakeError(rpc.InternalError, "Failed to edit offline notifications: "+err.Error(), nil)
	}
	return nil, nil
}

// setOfflineNotificationEnable 是 enable/disable 的共享实现。
func setOfflineNotificationEnable(req *rpc.JsonRpcRequest, enable bool) *rpc.JsonRpcError {
	var uuids []string
	if err := req.BindParams(&uuids); err != nil {
		return rpc.MakeError(rpc.InvalidParams, "Invalid request body: "+err.Error(), nil)
	}
	notifications := make([]models.OfflineNotification, 0, len(uuids))
	for _, uuid := range uuids {
		notifications = append(notifications, models.OfflineNotification{Client: uuid, Enable: enable})
	}
	err := dbcore.GetDBInstance().Model(&models.OfflineNotification{}).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "client"}},
			DoUpdates: clause.AssignmentColumns([]string{"enable"}),
		}).
		Select("client", "enable").Create(notifications).Error
	if err != nil {
		return rpc.MakeError(rpc.InternalError, "Failed to update offline notifications: "+err.Error(), nil)
	}
	return nil
}

func adminEnableOfflineNotification(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	if e := setOfflineNotificationEnable(req, true); e != nil {
		return nil, e
	}
	return nil, nil
}

func adminDisableOfflineNotification(_ context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
	if e := setOfflineNotificationEnable(req, false); e != nil {
		return nil, e
	}
	return nil, nil
}
