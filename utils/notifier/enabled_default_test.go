package notifier

import (
	"testing"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	messageevent "github.com/Aone2233/nekomari/database/models/messageEvent"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/config/configtest"
)

func TestOfflineNotificationsAreOnByDefault(t *testing.T) {
	setupNotifierTestDB(t)
	node := notifierTestNode(t, "offline-default")
	configtest.OnByDefault(t, config.NotificationEnabledKey, func(*testing.T, bool) bool {
		_, enabled := getNotificationConfig(node)
		return enabled
	})
}

func TestExpireNotificationsAreOnByDefault(t *testing.T) {
	setupNotifierTestDB(t)
	node := notifierTestNode(t, "expire-default")
	db := dbcore.GetDBInstance()
	t.Cleanup(func() { db.Where("uuid = ?", node).Delete(&models.Client{}) })
	expire := func(days int) {
		t.Helper()
		if err := db.Model(&models.Client{}).Where("uuid = ?", node).
			Update("expired_at", time.Now().UTC().AddDate(0, 0, days)).Error; err != nil {
			t.Fatal(err)
		}
	}
	check := func() bool {
		testRecorder.reset()
		CheckExpire()
		return testRecorder.sawEvent(messageevent.Expire)
	}

	// Within the seven days that a missing number of days stands for. That number went through
	// a type assertion which only a saved one passed.
	expire(5)
	configtest.OnByDefault(t, config.ExpireNotificationEnabledKey, func(t *testing.T, readable bool) bool {
		if readable {
			configtest.Without(t, config.ExpireNotificationLeadDaysKey)
		}
		return check()
	})

	t.Run("the number of days is kept to", func(t *testing.T) {
		configtest.Without(t, config.ExpireNotificationEnabledKey, config.ExpireNotificationLeadDaysKey)
		expire(9)
		if check() {
			t.Error("a message nine days ahead without a setting, want seven")
		}
		if err := config.Set(config.ExpireNotificationLeadDaysKey, 10); err != nil {
			t.Fatal(err)
		}
		if !check() {
			t.Error("no message nine days ahead with ten set")
		}
	})
}
