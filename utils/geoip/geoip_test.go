package geoip_test

import (
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Aone2233/nekomari/utils/geoip"
)

// TestMmdb 覆盖"下载 -> 校验 -> 原子替换 -> 重载 -> 查询"整条链路，也是唯一走真实
// MaxMind 读取路径的用例。
//
// 下载源换成仓库内的 testdata/GeoLite2-Country.mmdb（2232 字节的 MaxMind DB v2.0
// 文件，四条网络），由 httptest 提供；落地目录换成 t.TempDir()。改动之前它现场从
// raw.githubusercontent.com 拉 8.5 MB 的库：v1.8.32 的 CI run 51941119013 就是被上游
// 503 打红的，红的是一个与改动无关的 job。而 utils/geoip/data 早已 gitignore，CI 上
// 永远为空，所以每一轮都得重新下一次。
func TestMmdb(t *testing.T) {
	payload, err := os.ReadFile(filepath.Join("testdata", "GeoLite2-Country.mmdb"))
	if err != nil {
		t.Fatalf("读取内置 mmdb fixture 失败: %v", err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	t.Cleanup(server.Close)

	restoreURL := geoip.GeoIpUrl
	geoip.GeoIpUrl = server.URL
	t.Cleanup(func() { geoip.GeoIpUrl = restoreURL })

	restorePath := geoip.GeoIpFilePath
	geoip.GeoIpFilePath = filepath.Join(t.TempDir(), "GeoLite2-Country.mmdb")
	t.Cleanup(func() { geoip.GeoIpFilePath = restorePath })

	service, err := geoip.NewMaxMindGeoIPService()
	testIpAddr(t, service, err)

	// testIpAddr 只要求"有国家字段"，任何一份能用的库都能过；这里把取值钉死，证明加载
	// 的是 fixture 本身，而不是某次下载留在盘上的旧库。
	for _, addr := range []string{"8.8.8.8", "2001:4860:4860::8888"} {
		record, err := service.GetGeoInfo(net.ParseIP(addr))
		if err != nil {
			t.Fatalf("%s 查询失败: %v", addr, err)
		}
		if record == nil || record.ISOCode != "US" || record.Name != "United States" {
			t.Fatalf("%s 的国家信息 = %v，期望 US/United States", addr, record)
		}
	}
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
