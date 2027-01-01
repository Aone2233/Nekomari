package notifier

import (
	"fmt"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/models"
	messageevent "github.com/Aone2233/nekomari/database/models/messageEvent"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/pkg/timeutil"
	"github.com/Aone2233/nekomari/utils/messageSender"
	"github.com/Aone2233/nekomari/utils/renewal"
)

func CheckExpireScheduledWork() {
	CheckExpire()
}

func CheckExpire() {
	// The fallbacks are the defaults of the panel, see config.Settings: GetAs saves them.
	enabled, err := config.GetAs[bool](config.ExpireNotificationEnabledKey, true)
	if err != nil {
		return
	}

	clients_all, err := clients.GetAllClientBasicInfo()
	if err != nil {
		return
	}

	checkTime := time.Now().UTC()

	// 过期提醒检查（仅当启用过期通知时）
	if enabled {
		notificationLeadDays, err := config.GetAs[int](config.ExpireNotificationLeadDaysKey, 7)
		if err != nil {
			return
		}

		type clientToExpireInfo struct {
			Name     string
			DaysLeft int
		}

		var clientLeadToExpire []clientToExpireInfo

		for _, client := range clients_all {
			if client.ExpiredAt == nil {
				continue
			}
			clientExpireTime := client.ExpiredAt.UTC()

			if clientExpireTime.Before(checkTime) {
				continue
			}

			notificationThreshold := checkTime.In(time.Local).AddDate(0, 0, notificationLeadDays).UTC()

			if clientExpireTime.Before(notificationThreshold) || clientExpireTime.Equal(notificationThreshold) {
				daysLeft := timeutil.SystemDateDistance(checkTime, clientExpireTime)

				clientLeadToExpire = append(clientLeadToExpire, clientToExpireInfo{
					Name:     client.Name,
					DaysLeft: daysLeft,
				})
			}
		}

		if len(clientLeadToExpire) > 0 {
			message := ""
			for _, clientInfo := range clientLeadToExpire {
				message += fmt.Sprintf("• %s (%dd)\n", clientInfo.Name, clientInfo.DaysLeft)
			}
			_ = messageSender.SendNotification(models.EventMessage{
				Event:   messageevent.Expire,
				Time:    time.Now().UTC(),
				Message: message,
				Emoji:   "⏳",
			})
		}
	}

	for _, client := range clients_all {
		renewal.CheckAndAutoRenewal(client)
	}
}
