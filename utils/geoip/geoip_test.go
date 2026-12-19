package geoip_test

import (
	"net"
	"testing"

	"github.com/Aone2233/nekomari/utils/geoip"
)

// 测试GeoIP数据库的初始化和更新功能
func TestMmdb(t *testing.T) {
	service, err := geoip.NewMaxMindGeoIPService()
	testIpAddr(t, service, err)
}

func TestIpApi(t *testing.T) {
	service, err := geoip.NewIPAPIService()
	testIpAddr(t, service, err)
}

func TestGeojs(t *testing.T) {
	service, err := geoip.NewGeoJSService()
	testIpAddr(t, service, err)
}

func TestIpInfo(t *testing.T) {
	service, err := geoip.NewIPInfoService()
	testIpAddr(t, service, err)
}

func testIpAddr(t *testing.T, service geoip.GeoIPService, initErr error) {
	t.Helper()
	if initErr != nil {
		t.Fatalf("initialize GeoIP provider: %v", initErr)
	}
	t.Cleanup(func() {
		if err := service.Close(); err != nil {
			t.Error(err)
		}
	})
	// Exercise each provider directly. A cached lookup from another provider
	// must not make this integration test pass.
	for _, addr := range []string{"8.8.8.8", "2001:4860:4860::8888"} {
		record, err := service.GetGeoInfo(net.ParseIP(addr))
		if err != nil {
			t.Errorf("%s lookup for %s: %v", service.Name(), addr, err)
			continue
		}
		if record == nil || (record.ISOCode == "" && record.Name == "") {
			t.Errorf("%s missing country for %s", service.Name(), addr)
			continue
		}
		t.Logf("%s [%s] %s - %s", service.Name(), addr, record.ISOCode, record.Name)
	}
}

func TestUnicodeEmoji(t *testing.T) {
	ISOCode := "CN"
	emoji := geoip.GetRegionUnicodeEmoji(ISOCode)
	if emoji != "🇨🇳" {
		t.Errorf("Expected emoji for %s, got %s", ISOCode, emoji)
	}
	t.Logf("Emoji for %s: %s", ISOCode, emoji)
}
