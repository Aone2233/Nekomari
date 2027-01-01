package client

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/eventlog"
	"github.com/Aone2233/nekomari/utils/geoip"
	logger "github.com/Aone2233/nekomari/utils/log"
	"gorm.io/gorm"
)

// saveClientBasicInfo stores what an agent reports about its host, and records an ip_change event when
// that replaces a public address the panel knew with another one.
//
// The event is written after the save. An upload that is not stored is sent again, and recording it
// first would leave one more row for the same change on every attempt.
func saveClientBasicInfo(ctx context.Context, uuid string, info map[string]interface{}) error {
	db := dbcore.GetDBInstance().WithContext(ctx)
	changes, eventErr := addressChanges(db, uuid, info)
	if err := clients.SaveClientInfoContext(ctx, info); err != nil {
		return err
	}
	if eventErr == nil && len(changes) > 0 {
		eventErr = eventlog.Record(ctx, db, uuid, eventlog.KindIPChange, time.Now().UTC(), changes)
	}
	if eventErr != nil {
		logger.Warnf("client-api", "Failed to record address event for client %s: %v", uuid, eventErr)
	}
	return nil
}

// addressChanges returns the families whose reported address differs from the stored one.
//
// Empty means "the probe did not answer", never "the address is gone", so an empty reported or
// stored value is not compared -- the same rule the traffic accounting applies to a missing boot
// identity, and the reason a node behind a failed v6 probe does not log a change every round.
func addressChanges(db *gorm.DB, uuid string, info map[string]interface{}) (map[string][2]string, error) {
	reported := eventlog.Link{IPv4: stringField(info, "ipv4"), IPv6: stringField(info, "ipv6")}
	if reported.IPv4 == "" && reported.IPv6 == "" {
		return nil, nil
	}
	var stored struct {
		IPv4 string
		IPv6 string
	}
	err := db.Model(&models.Client{}).Select("ipv4", "ipv6").Where("uuid = ?", uuid).Take(&stored).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// A node registers before it reports; there is nothing to compare yet.
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return eventlog.IPChanges(eventlog.Link{IPv4: stored.IPv4, IPv6: stored.IPv6}, reported), nil
}

func stringField(info map[string]interface{}, key string) string {
	value, ok := info[key].(string)
	if !ok {
		return ""
	}
	return value
}

func appendClientRegionFromGeoIP(info map[string]interface{}) {
	// The fallback is the default of the panel, see config.Settings: GetAs saves it.
	cfg, err := config.GetAs[bool](config.GeoIpEnabledKey, true)
	if err != nil || !cfg {
		return
	}

	for _, key := range []string{"ipv4", "ipv6"} {
		ipStr, ok := info[key].(string)
		if !ok || ipStr == "" {
			continue
		}
		ip := net.ParseIP(ipStr)
		if ip == nil {
			continue
		}
		record, _ := geoip.GetGeoInfo(ip)
		if record == nil {
			continue
		}
		region := geoip.GetRegionUnicodeEmoji(record.ISOCode)
		if region == "" {
			continue
		}
		info["region"] = region
		return
	}
}
