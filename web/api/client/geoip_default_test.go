package client

import (
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/config/configtest"
	"github.com/Aone2233/nekomari/utils/geoip"
)

func TestRegionFromGeoIPIsOnByDefault(t *testing.T) {
	flags.DatabaseType = "sqlite"
	flags.DatabaseFile = "file:geoip_default?mode=memory&cache=shared"
	dbcore.GetDBInstance()
	previous := geoip.CurrentProvider
	geoip.CurrentProvider = staticGeoIPProvider{name: t.Name(), iso: "SG"}
	t.Cleanup(func() { geoip.CurrentProvider = previous })

	configtest.OnByDefault(t, config.GeoIpEnabledKey, func(*testing.T, bool) bool {
		info := map[string]any{"ipv4": "8.8.4.4"}
		appendClientRegionFromGeoIP(info)
		return info["region"] != nil
	})
}
