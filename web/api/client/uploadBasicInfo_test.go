package client

import (
	"encoding/json"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/eventlog"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"github.com/Aone2233/nekomari/utils/geoip"
)

type staticGeoIPProvider struct {
	name string
	iso  string
}

func (p staticGeoIPProvider) Name() string {
	return p.name
}

func (p staticGeoIPProvider) GetGeoInfo(ip net.IP) (*geoip.GeoInfo, error) {
	return &geoip.GeoInfo{ISOCode: p.iso, Name: p.iso}, nil
}

func (p staticGeoIPProvider) UpdateDatabase() error {
	return nil
}

func (p staticGeoIPProvider) Close() error {
	return nil
}

func TestV2BasicInfoFillsRegionFromGeoIP(t *testing.T) {
	flags.DatabaseType = "sqlite"
	flags.DatabaseFile = "file:v2_basic_info_geoip?mode=memory&cache=shared"

	db := dbcore.GetDBInstance()
	if err := config.Set(config.GeoIpEnabledKey, true); err != nil {
		t.Fatalf("enable geoip: %v", err)
	}

	oldProvider := geoip.CurrentProvider
	geoip.CurrentProvider = staticGeoIPProvider{name: t.Name(), iso: "SG"}
	t.Cleanup(func() {
		geoip.CurrentProvider = oldProvider
	})

	clientUUID := "client-v2-geoip"
	now := time.Now().UTC()
	if err := db.Create(&models.Client{
		UUID:      clientUUID,
		Token:     "token-v2-geoip",
		Name:      "client_v2_geoip",
		CreatedAt: now,
		UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}

	resp := handleV2RPC(clientUUID, v2.RawRequest{
		JSONRPC: v2.Version,
		Method:  v2.MethodAgentBasicInfo,
		Params:  json.RawMessage(`{"info":{"ipv4":"8.8.8.8"}}`),
		ID:      "basic-info",
	}, false)
	if resp.Error != nil {
		t.Fatalf("v2 basic info failed: %+v", resp.Error)
	}

	var got models.Client
	if err := db.First(&got, "uuid = ?", clientUUID).Error; err != nil {
		t.Fatalf("load client: %v", err)
	}
	want := geoip.GetRegionUnicodeEmoji("SG")
	if got.Region != want {
		t.Fatalf("expected GeoIP region to be saved, got %q", got.Region)
	}
}

// Through the RPC handler, because that is where this was lost: the comparison had its own test and
// passed it, while the handler every agent talks to saved the new address without calling it.
func TestV2BasicInfoRecordsAddressChange(t *testing.T) {
	flags.DatabaseType = "sqlite"
	flags.DatabaseFile = "file:v2_basic_info_address?mode=memory&cache=shared"

	db := dbcore.GetDBInstance()
	const clientUUID = "client-v2-address"
	if err := db.Create(&models.Client{UUID: clientUUID, Token: "token-v2-address"}).Error; err != nil {
		t.Fatalf("create client: %v", err)
	}
	upload := func(info string) *v2.RPCError {
		return handleV2RPC(clientUUID, v2.RawRequest{
			JSONRPC: v2.Version,
			Method:  v2.MethodAgentBasicInfo,
			Params:  json.RawMessage(`{"info":` + info + `}`),
			ID:      "basic-info",
		}, false).Error
	}

	for _, step := range []struct {
		name, info string
		wantErr    bool
		want       []string
	}{
		{"the first address replaces nothing", `{"ipv4":"203.0.113.7","ipv6":""}`, false, nil},
		{"the same address again", `{"ipv4":"203.0.113.7","ipv6":"2001:db8::7"}`, false, nil},
		{"a probe that got no answer", `{"ipv4":"","ipv6":"2001:db8::7"}`, false, nil},
		{"a known address back after a failed probe", `{"ipv4":"203.0.113.7","ipv6":"2001:db8::7"}`, false, nil},
		// It is sent again until it is stored, and must not leave a row for every attempt.
		{"an upload that is refused", `{"ipv4":"203.0.113.9","cpu_cores":-1}`, true, nil},
		{"another address", `{"ipv4":"203.0.113.9","ipv6":"2001:db8::7"}`, false,
			[]string{`{"ipv4":["203.0.113.7","203.0.113.9"]}`}},
		{"that address again", `{"ipv4":"203.0.113.9","ipv6":"2001:db8::7"}`, false,
			[]string{`{"ipv4":["203.0.113.7","203.0.113.9"]}`}},
	} {
		if err := upload(step.info); (err != nil) != step.wantErr {
			t.Fatalf("%s: upload error = %+v, want an error: %v", step.name, err, step.wantErr)
		}
		var got []string
		if err := db.Model(&models.Event{}).Where("client_uuid = ? AND kind = ?", clientUUID, eventlog.KindIPChange).
			Order("id").Pluck("detail", &got).Error; err != nil {
			t.Fatalf("%s: read events: %v", step.name, err)
		}
		if !slices.Equal(got, step.want) {
			t.Fatalf("%s: events = %q, want %q", step.name, got, step.want)
		}
	}
}
