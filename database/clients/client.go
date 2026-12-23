package clients

import (
	"context"
	"encoding/json"
	"fmt"
	logger "github.com/Aone2233/nekomari/utils/log"
	"math"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/database/tasks"
	"github.com/Aone2233/nekomari/internal/clientguard"
	"github.com/Aone2233/nekomari/internal/cycle"
	"github.com/Aone2233/nekomari/internal/pingguard"
	"github.com/Aone2233/nekomari/internal/trafficcycle"
	"github.com/Aone2233/nekomari/utils"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func DeleteClient(clientUuid string) error {
	return DeleteClientAndReset(context.Background(), clientUuid, nil)
}

func DeleteClientAndReset(ctx context.Context, clientUUID string, reset func()) error {
	return clientguard.With(ctx, clientUUID, func() error {
		if err := dbcore.GetDBInstance().WithContext(ctx).Delete(&models.Client{}, "uuid = ?", clientUUID).Error; err != nil {
			return err
		}
		if reset != nil {
			reset()
		}
		return nil
	})
}

func SaveClientInfo(update map[string]interface{}) error {
	return SaveClientInfoContext(context.Background(), update)
}

func SaveClientInfoContext(ctx context.Context, update map[string]interface{}) error {
	db := dbcore.GetDBInstance().WithContext(ctx)
	clientUUID, ok := update["uuid"].(string)
	if !ok || clientUUID == "" {
		return fmt.Errorf("invalid client UUID")
	}

	// 确保更新的字段不为空
	if len(update) == 0 {
		return fmt.Errorf("no fields to update")
	}

	update["updated_at"] = time.Now().UTC()

	toFloat64 := func(value interface{}) (float64, bool) {
		switch typed := value.(type) {
		case float64:
			return typed, true
		case float32:
			return float64(typed), true
		case int:
			return float64(typed), true
		case int8:
			return float64(typed), true
		case int16:
			return float64(typed), true
		case int32:
			return float64(typed), true
		case int64:
			return float64(typed), true
		case uint:
			return float64(typed), true
		case uint8:
			return float64(typed), true
		case uint16:
			return float64(typed), true
		case uint32:
			return float64(typed), true
		case uint64:
			return float64(typed), true
		case json.Number:
			parsed, err := typed.Float64()
			if err != nil {
				return 0, false
			}
			return parsed, true
		default:
			return 0, false
		}
	}

	checkOptionalInt := func(name, key string, maxValue float64) error {
		value, exists := update[key]
		if !exists || value == nil {
			return nil
		}

		numericValue, ok := toFloat64(value)
		if !ok {
			return fmt.Errorf("%s must be a valid number", name)
		}
		if numericValue < 0 || numericValue > maxValue {
			return fmt.Errorf("%s must be a valid non-negative number: %v", name, value)
		}
		return nil
	}

	verify := func(update map[string]interface{}) error {
		if err := checkOptionalInt("Cpu.Cores", "cpu_cores", math.MaxInt-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Cpu.PhysicalCores", "cpu_physical_cores", math.MaxInt-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Ram.Total", "mem_total", math.MaxInt64-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Swap.Total", "swap_total", math.MaxInt64-1); err != nil {
			return err
		}
		if err := checkOptionalInt("Disk.Total", "disk_total", math.MaxInt64-1); err != nil {
			return err
		}
		return nil
	}

	if err := verify(update); err != nil {
		return err
	}

	// Agent-controlled maps may report host facts, never credentials or policy.
	fields := []string{"cpu_name", "cpu_cores", "cpu_physical_cores", "arch", "os", "kernel_version",
		"ipv4", "ipv6", "mem_total", "swap_total", "disk_total", "gpu_name", "virtualization",
		"version", "icmp_capability", "region", "updated_at"}
	err := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Select(fields).Updates(update).Error
	if err != nil {
		return err
	}
	return nil
}

// CreateClient 创建新客户端
func CreateClient() (clientUUID, token string, err error) {
	return createClientWith(dbcore.GetDBInstance(), "", tasks.CreateClientWithDefaultPing, tasks.ReloadPingSchedule)
}

func CreateClientWithName(name string) (clientUUID, token string, err error) {
	return createClientWith(dbcore.GetDBInstance(), name, tasks.CreateClientWithDefaultPing, tasks.ReloadPingSchedule)
}

func createClientWith(db *gorm.DB, name string, create func(context.Context, *gorm.DB, *models.Client) (bool, error), reload func() error) (clientUUID, token string, err error) {
	if db == nil || create == nil || reload == nil {
		return "", "", fmt.Errorf("client creation is unavailable")
	}
	token = utils.GenerateToken()
	clientUUID = uuid.New().String()
	if name == "" {
		name = "client_" + clientUUID[0:8]
	}
	client := models.Client{
		UUID:      clientUUID,
		Token:     token,
		Name:      name,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}

	changed := false
	err = pingguard.WithDefaultRoster(context.Background(), func() error {
		return clientguard.With(context.Background(), clientUUID, func() error {
			var err error
			changed, err = create(context.Background(), db, &client)
			return err
		})
	})
	if err != nil {
		return "", "", err
	}
	if changed {
		// The node and token already committed; do not hide them from the
		// caller if schedule reconciliation has to retry.
		if err := reload(); err != nil {
			logger.ErrorArgs("clients", "Failed to reload default-on ping tasks for new client:", err)
		}
	}
	return clientUUID, token, nil
}

/*
// GetAllClients 获取所有客户端配置

	func getAllClients() (clients []models.Client, err error) {
		db := dbcore.GetDBInstance()
		err = db.Find(&clients).Error
		if err != nil {
			return nil, err
		}
		return clients, nil
	}
*/
func GetClientByUUID(uuid string) (client models.Client, err error) {
	db := dbcore.GetDBInstance()
	err = db.Where("uuid = ?", uuid).First(&client).Error
	if err != nil {
		return models.Client{}, err
	}
	return client, nil
}

func GetClientTokenByUUID(uuid string) (token string, err error) {
	db := dbcore.GetDBInstance()
	var client models.Client
	err = db.Where("uuid = ?", uuid).First(&client).Error
	if err != nil {
		return "", err
	}
	return client.Token, nil
}

func GetAllClientBasicInfo() (clients []models.Client, err error) {
	db := dbcore.GetDBInstance()
	err = db.Find(&clients).Error
	if err != nil {
		return nil, err
	}
	return clients, nil
}

func SaveClient(updates map[string]interface{}) error {
	db := dbcore.GetDBInstance()
	clientUUID, ok := updates["uuid"].(string)
	if !ok || clientUUID == "" {
		return fmt.Errorf("invalid client UUID")
	}
	for field := range updates {
		if strings.EqualFold(strings.Trim(field, "`\"[] "), "token") {
			return fmt.Errorf("use rotateClientToken to change an agent credential")
		}
	}

	// 确保更新的字段不为空
	if len(updates) == 0 {
		return fmt.Errorf("no fields to update")
	}

	if v, exists := updates["traffic_limit"]; exists {
		if val, ok := v.(float64); ok {
			if val < 0 || val > math.MaxInt64-1 {
				return fmt.Errorf("traffic_limit must be a valid non-negative int64 value, got %v", val)
			}
		}
	}
	if value, exists := updates["expired_at"]; exists {
		switch typed := value.(type) {
		case nil:
			updates["expired_at"] = nil
		case time.Time:
			updates["expired_at"] = typed.UTC()
		case *time.Time:
			if typed == nil {
				updates["expired_at"] = nil
			} else {
				updates["expired_at"] = typed.UTC()
			}
		case string:
			stamp, err := time.Parse(time.RFC3339Nano, typed)
			if err != nil {
				return fmt.Errorf("expired_at must be an RFC3339 timestamp with a timezone: %w", err)
			}
			updates["expired_at"] = stamp.UTC()
		default:
			return fmt.Errorf("expired_at must be an RFC3339 timestamp with a timezone")
		}
	}

	// A node's billing period is stored as six columns that only make sense together: a mode with a
	// day, a time, an interval and a zone. Validating them here rather than only in
	// admin:setClientCycle closes the other way in -- admin:editClient takes a free map -- because a
	// mode the panel cannot resolve would make every later report of that node log a failure, and a
	// day of 0 would leave the panel quietly accumulating nothing.
	if err := validateCycleUpdate(db, clientUUID, updates); err != nil {
		return err
	}

	updates["updated_at"] = time.Now().UTC()

	err := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Updates(updates).Error
	if err != nil {
		return err
	}
	return nil
}

// cycleColumns is the billing-period fields, named once so a partial update can be validated against
// the row it applies to instead of against zero values.
var cycleColumns = []string{"cycle_mode", "cycle_reset_day", "cycle_reset_time", "cycle_interval_days", "cycle_anchor_at", "cycle_timezone"}

func validateCycleUpdate(db *gorm.DB, clientUUID string, updates map[string]interface{}) error {
	touched := false
	for _, column := range cycleColumns {
		if _, ok := updates[column]; ok {
			touched = true
			break
		}
	}
	if !touched {
		return nil
	}
	var current models.Client
	if err := db.Select(cycleColumns).Where("uuid = ?", clientUUID).Take(&current).Error; err != nil {
		return err
	}
	_, err := cycleConfigFromUpdate(current, updates)
	return err
}

// cycleConfigFromUpdate overlays the fields this update carries onto the stored config and validates
// the result. JSON numbers arrive as float64, so the conversions are explicit rather than by
// reflection: a stray "many" for a day is an error, not a zero.
func cycleConfigFromUpdate(current models.Client, updates map[string]interface{}) (cycle.Config, error) {
	cfg := trafficcycle.ConfigOf(current)
	asInt := func(key string) (int, error) {
		switch value := updates[key].(type) {
		case float64:
			if value != math.Trunc(value) || value < -1e9 || value > 1e9 {
				return 0, fmt.Errorf("%s must be a whole number", key)
			}
			return int(value), nil
		case int:
			return value, nil
		case json.Number:
			parsed, err := value.Int64()
			if err != nil {
				return 0, fmt.Errorf("%s must be a whole number", key)
			}
			return int(parsed), nil
		default:
			return 0, fmt.Errorf("%s must be a whole number, got %T", key, updates[key])
		}
	}

	if value, ok := updates["cycle_mode"]; ok {
		mode, isString := value.(string)
		if !isString {
			return cfg, fmt.Errorf("cycle_mode must be a string")
		}
		cfg.Mode = cycle.Mode(mode)
	}
	if _, ok := updates["cycle_reset_day"]; ok {
		day, err := asInt("cycle_reset_day")
		if err != nil {
			return cfg, err
		}
		cfg.ResetDay = day
	}
	if value, ok := updates["cycle_reset_time"]; ok {
		text, isString := value.(string)
		if !isString {
			return cfg, fmt.Errorf("cycle_reset_time must be a string")
		}
		cfg.ResetTime = text
	}
	if _, ok := updates["cycle_interval_days"]; ok {
		days, err := asInt("cycle_interval_days")
		if err != nil {
			return cfg, err
		}
		cfg.IntervalDays = days
	}
	if value, ok := updates["cycle_anchor_at"]; ok {
		switch typed := value.(type) {
		case nil:
			cfg.Anchor = nil
		case string:
			if typed == "" {
				cfg.Anchor = nil
			} else {
				// RFC3339Nano, because the value the panel hands back to its own form is a Go
				// time.Time marshalled with sub-second precision when the operator picked one: refusing
				// it would make an unchanged form fail to save.
				anchor, err := time.Parse(time.RFC3339Nano, typed)
				if err != nil {
					return cfg, fmt.Errorf("cycle_anchor_at must be RFC3339")
				}
				cfg.Anchor = &anchor
			}
		default:
			return cfg, fmt.Errorf("cycle_anchor_at must be an RFC3339 string")
		}
	}
	if value, ok := updates["cycle_timezone"]; ok {
		text, isString := value.(string)
		if !isString {
			return cfg, fmt.Errorf("cycle_timezone must be a string")
		}
		cfg.Timezone = text
	}
	return cfg.Normalize()
}

// SetAgentUpdateState writes the rollout state the panel has persisted for one
// node: the target it should run (empty means "track releases") and whether a
// cleared target still has to be delivered.
//
// pendingClear only matters when target is empty. An explicit target supersedes
// any pending clear, because the operator has just said what the node should
// run; a clear that could not be delivered needs the marker so the next connect
// re-sends it.
//
// SetAgentUpdateState 写入面板为某个节点持久化的 rollout 状态：应运行的版本
// （空表示跟随发布），以及被清除的目标是否仍待下发。
//
// pendingClear 只在 target 为空时有意义。显式目标会覆盖任何待下发的清除标记，
// 因为操作员刚刚明确了该节点应运行的版本；而未能送达的清除需要这个标记，才能在
// 下次连接时重发。
func SetAgentUpdateState(clientUUID, target string, pendingClear bool) error {
	db := dbcore.GetDBInstance()
	target = strings.TrimSpace(target)
	if target != "" {
		pendingClear = false
	}
	result := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Updates(map[string]interface{}{
		"target_version":               target,
		"target_version_pending_clear": pendingClear,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("no such client: %s", clientUUID)
	}
	return nil
}

// SetTargetVersion records the agent version the panel wants this node to run.
//
// An empty target clears the pin, so the node tracks releases again. The panel
// stores this per node rather than relying on the dispatch that just happened:
// a node that is offline during a rollout, or an agent that restarted and lost
// the in-memory target, re-learns it when it next connects. Writing a target
// also settles any pending clear: the target is now decided.
//
// SetTargetVersion 记录面板希望该节点运行的 agent 版本。
//
// 空目标表示清除钉版本，节点重新跟随发布。面板按节点持久化，而不是只依赖刚刚
// 那次下发：rollout 期间离线的节点、或重启后丢失内存目标的 agent，会在下次连接
// 时重新获知目标。写入目标同时会结清待下发的清除标记：目标此刻已确定。
func SetTargetVersion(clientUUID, target string) error {
	return SetAgentUpdateState(clientUUID, target, false)
}

// SetTargetVersionClearPending flips only the pending-clear marker, leaving the
// target itself alone. The connection handler calls it once an explicit clear
// has actually been written to the node.
//
// SetTargetVersionClearPending 只翻转“清除待下发”标记，不改动目标本身。连接
// 处理逻辑在显式清除真正写到节点之后调用它。
func SetTargetVersionClearPending(clientUUID string, pending bool) error {
	db := dbcore.GetDBInstance()
	result := db.Model(&models.Client{}).Where("uuid = ?", clientUUID).Update("target_version_pending_clear", pending)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return fmt.Errorf("no such client: %s", clientUUID)
	}
	return nil
}

// AgentUpdateState returns the rollout state the panel has persisted for one
// node. An empty target means the node tracks releases; pendingClear means an
// empty target still has to be delivered before that is actually true on the
// node. An unknown node is an error so a caller cannot mistake a stale UUID for
// "no pin".
//
// AgentUpdateState 返回面板为某个节点持久化的 rollout 状态。空目标表示节点跟随
// 发布；pendingClear 表示这个空目标仍需下发一次，节点侧才算真的解除钉版本。
// 节点不存在时返回错误，避免调用方把过期的 UUID 误认为“未钉版本”。
func AgentUpdateState(clientUUID string) (target string, pendingClear bool, err error) {
	db := dbcore.GetDBInstance()
	var client models.Client
	if err := db.Select("target_version", "target_version_pending_clear").Where("uuid = ?", clientUUID).First(&client).Error; err != nil {
		return "", false, err
	}
	return strings.TrimSpace(client.TargetVersion), client.TargetVersionPendingClear, nil
}

// GetTargetVersion returns the persisted rollout target for one node. An empty
// result means the node follows releases; an unknown node is an error so a
// caller cannot mistake a stale UUID for "no pin".
//
// GetTargetVersion 返回某个节点已持久化的 rollout 目标。空结果表示该节点跟随发布；
// 节点不存在时返回错误，避免调用方把过期的 UUID 误认为“未钉版本”。
func GetTargetVersion(clientUUID string) (string, error) {
	target, _, err := AgentUpdateState(clientUUID)
	return target, err
}
