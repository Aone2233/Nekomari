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

func getClientIPType(ip net.IP) int {
	// 0:ipv4 1:ipv6 -1:错误的输入
	if ip == nil {
		return -1
	}
	if ip.To4() == nil {
		return 1
	} else {
		return 0
	}
}

func saveClientBasicInfo(info map[string]interface{}, uuid string, fallbackIP string) error {
	info["uuid"] = uuid
	// Before the fallback fills in an unprobed family: the fallback is the connection peer, which is
	// a relay hop rather than the node's public address, and comparing it would turn a proxy in
	// front of the panel into a stream of address changes.
	if err := recordAddressEvent(context.Background(), uuid, info); err != nil {
		logger.Warnf("client-api", "Failed to record address event for client %s: %v", uuid, err)
	}
	applyFallbackClientIP(info, fallbackIP)
	appendClientRegionFromGeoIP(info)
	return clients.SaveClientInfo(info)
}

// recordAddressEvent records an ip_change event when a family the panel had a value for now
// reports a different, non-empty one.
//
// Empty means "the probe did not answer", never "the address is gone", so an empty reported or
// stored value is not compared -- the same rule the traffic accounting applies to a missing boot
// identity, and the reason a node behind a failed v6 probe does not log a change every round.
func recordAddressEvent(ctx context.Context, uuid string, info map[string]interface{}) error {
	return recordAddressEventOn(ctx, dbcore.GetDBInstance(), uuid, info)
}

// recordAddressEventOn is the part that can be tested without the panel's global database handle.
func recordAddressEventOn(ctx context.Context, db *gorm.DB, uuid string, info map[string]interface{}) error {
	reported := eventlog.Link{IPv4: stringField(info, "ipv4"), IPv6: stringField(info, "ipv6")}
	if reported.IPv4 == "" && reported.IPv6 == "" {
		return nil
	}
	var stored struct {
		IPv4 string
		IPv6 string
	}
	err := db.Model(&models.Client{}).Select("ipv4", "ipv6").Where("uuid = ?", uuid).Take(&stored).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		// A node registers before it reports; there is nothing to compare yet.
		return nil
	}
	if err != nil {
		return err
	}
	changes := eventlog.IPChanges(eventlog.Link{IPv4: stored.IPv4, IPv6: stored.IPv6}, reported)
	if len(changes) == 0 {
		return nil
	}
	return eventlog.Record(ctx, db, uuid, eventlog.KindIPChange, time.Now().UTC(), changes)
}

func stringField(info map[string]interface{}, key string) string {
	value, ok := info[key].(string)
	if !ok {
		return ""
	}
	return value
}

func applyFallbackClientIP(info map[string]interface{}, fallbackIP string) {
	if hasClientIP(info) {
		return
	}
	ip := net.ParseIP(fallbackIP)

	switch getClientIPType(ip) {
	case 0:
		info["ipv4"] = fallbackIP
	case 1:
		info["ipv6"] = fallbackIP
	}
}

func hasClientIP(info map[string]interface{}) bool {
	if ipv4, ok := info["ipv4"].(string); ok && ipv4 != "" {
		return true
	}
	if ipv6, ok := info["ipv6"].(string); ok && ipv6 != "" {
		return true
	}
	return false
}

func appendClientRegionFromGeoIP(info map[string]interface{}) {
	cfg, err := config.GetAs[bool](config.GeoIpEnabledKey)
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
