package jsonrpc

import (
	"net"
	"testing"

	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/config/configtest"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/Aone2233/nekomari/utils/geoip"
)

type countryProvider struct{ geoip.EmptyProvider }

func (countryProvider) GetGeoInfo(net.IP) (*geoip.GeoInfo, error) {
	return &geoip.GeoInfo{ISOCode: "SG", Name: "Singapore"}, nil
}

func TestAdminTestGeoipIsOnByDefault(t *testing.T) {
	previous := geoip.CurrentProvider
	geoip.CurrentProvider = &countryProvider{}
	t.Cleanup(func() { geoip.CurrentProvider = previous })

	configtest.OnByDefault(t, config.GeoIpEnabledKey, func(t *testing.T, readable bool) bool {
		_, rpcErr := adminTestGeoip(adminContext(), &rpc.JsonRpcRequest{Params: map[string]any{"ip": "8.8.4.4"}})
		if rpcErr == nil {
			return true
		}
		// Off is the caller's to change, a setting that cannot be read is not.
		want := rpc.InvalidParams
		if !readable {
			want = rpc.InternalError
		}
		if rpcErr.Code != want {
			t.Errorf("error = %+v, want code %d", rpcErr, want)
		}
		return false
	})
}
