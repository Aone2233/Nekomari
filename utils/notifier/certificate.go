package notifier

// certificate.go
//
// 证书到期提醒。分档（7 / 3 / 1 天）而不是单一阈值：三天和一天需要不同的
// 处置，而一个阈值等于把两次提醒合并成一次太晚的提醒。
//
// 去重按 (任务, 节点, 档位) 而不是按"剩余天数"：证书从 7 天走到 6 天不该再报
// 一次，从 7 天跨到 3 天应该。冷却 20 小时，所以最多一天一条同档提醒 —— 没有
// 这条记录的话，每小时一次的检查会在一天里把同一句话发二十遍，然后操作员会
// 把这个通道关掉。

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	messageevent "github.com/Aone2233/nekomari/database/models/messageEvent"
	"github.com/Aone2233/nekomari/database/tasks"
	"github.com/Aone2233/nekomari/internal/certwatch"
	"github.com/Aone2233/nekomari/internal/metricstore"
	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/Aone2233/nekomari/utils/messageSender"
	"gorm.io/gorm/clause"
)

// certificateAlertCooldown is how long one (task, node, tier) stays quiet after
// being announced. Twenty hours rather than twenty-four so a daily schedule does
// not skip a day when the panel restarts at a slightly different time.
const certificateAlertCooldown = 20 * time.Hour

// CheckCertificateExpiry announces certificates that have entered an alert tier.
func CheckCertificateExpiry() {
	store := metricstore.GetStore()
	if store == nil {
		return
	}
	pingTasks, err := tasks.GetAllPingTasks()
	if err != nil {
		logger.Errorf("notifier", "certificate check: failed to load probe tasks: %v", err)
		return
	}
	nodes, err := clients.GetAllClientBasicInfo()
	if err != nil {
		logger.Errorf("notifier", "certificate check: failed to load nodes: %v", err)
		return
	}

	now := time.Now().UTC()
	rows, err := certwatch.Rows(context.Background(), store, pingTasks, nodes, now)
	if err != nil {
		logger.Errorf("notifier", "certificate check: failed to read readings: %v", err)
		return
	}
	if len(rows) == 0 {
		return
	}

	db := dbcore.GetDBInstance()
	var recorded []models.CertificateAlert
	if err := db.Find(&recorded).Error; err != nil {
		logger.Errorf("notifier", "certificate check: failed to load alert history: %v", err)
		return
	}
	lastNotified := make(map[certificateAlertKey]time.Time, len(recorded))
	for _, row := range recorded {
		lastNotified[certificateAlertKey{row.TaskID, row.Client, row.TierDays}] = row.LastNotified
	}

	due := dueCertificateAlerts(rows, lastNotified, func(client string) bool {
		// A maintenance window suppresses point-in-time facts, the same rule the
		// load and ping alerts follow: a host being rebuilt is not making its
		// certificate worse, and the operator asked for quiet.
		return For(now, client).Suppress
	}, now)
	if len(due) == 0 {
		return
	}

	var message strings.Builder
	message.WriteString("TLS 证书到期提醒：\n")
	for _, item := range due {
		message.WriteString("• ")
		message.WriteString(describeCertificate(item.row))
		message.WriteString("\n")
	}
	if err := messageSender.SendNotification(models.EventMessage{
		Event:   messageevent.Alert,
		Time:    now,
		Message: message.String(),
		Emoji:   "🔐",
	}); err != nil {
		// No history on a failed send: the next run must retry rather than
		// believe it already warned.
		logger.Errorf("notifier", "certificate check: failed to send notification: %v", err)
		return
	}

	for _, item := range due {
		record := models.CertificateAlert{
			TaskID:       item.row.TaskID,
			Client:       item.row.Client,
			TierDays:     item.tier,
			LastNotified: now,
		}
		if err := db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&record).Error; err != nil {
			logger.Errorf("notifier", "certificate check: failed to record alert: %v", err)
		}
	}
}

// certificateAlertKey identifies one announced tier of one certificate.
type certificateAlertKey struct {
	taskID uint
	client string
	tier   int
}

// certificateAlert is one row that is due to be announced.
type certificateAlert struct {
	row  certwatch.Row
	tier int
}

// dueCertificateAlerts is the whole decision, kept free of the database and the
// sender so it can be tested directly: which rows have entered a tier, which are
// quiet because that tier was announced within the cooldown, and which are
// suppressed by a maintenance window.
func dueCertificateAlerts(rows []certwatch.Row, lastNotified map[certificateAlertKey]time.Time, suppressed func(client string) bool, now time.Time) []certificateAlert {
	due := make([]certificateAlert, 0, len(rows))
	for _, row := range rows {
		tier, alerting := certwatch.TierDays(row.DaysLeft)
		if !alerting {
			continue
		}
		if suppressed != nil && suppressed(row.Client) {
			continue
		}
		key := certificateAlertKey{row.TaskID, row.Client, tier}
		if last, seen := lastNotified[key]; seen && now.Sub(last) < certificateAlertCooldown {
			continue
		}
		due = append(due, certificateAlert{row: row, tier: tier})
	}
	return due
}

// describeCertificate renders one row for a notification body.
func describeCertificate(row certwatch.Row) string {
	node := row.ClientName
	if node == "" {
		node = row.Client
	}
	task := row.TaskName
	if task == "" {
		task = fmt.Sprintf("#%d", row.TaskID)
	}
	if row.DaysLeft <= 0 {
		return fmt.Sprintf("%s / %s（%s）已过期", node, task, row.Target)
	}
	// Ceil, so half a day reads "1 天" rather than "0 天" — a countdown that
	// rounds to zero while the certificate is still valid is the kind of number
	// that gets ignored.
	return fmt.Sprintf("%s / %s（%s）还剩 %d 天", node, task, row.Target, int(math.Ceil(row.DaysLeft)))
}
