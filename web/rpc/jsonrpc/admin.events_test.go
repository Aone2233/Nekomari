package jsonrpc

import (
	"testing"

	"github.com/Aone2233/nekomari/pkg/rpc"
)

// A handler that nothing registered is a read path nobody can reach, and the failure is silent:
// the panel builds, the method metadata is absent, and the frontend gets "method not found".
func TestAdminGetEventsIsRegistered(t *testing.T) {
	for _, name := range rpc.ListMethods() {
		if name == "admin:getEvents" {
			return
		}
	}
	t.Fatal("admin:getEvents is not registered")
}

func TestAdminEventIntParamDefaultsAndCaps(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		def     int
		max     int
		want    int
		wantErr bool
	}{
		{name: "empty takes the default", raw: "", def: 100, max: 500, want: 100},
		{name: "inside the ceiling is kept", raw: "250", def: 100, max: 500, want: 250},
		{name: "above the ceiling is clamped, not rejected", raw: "10000", def: 100, max: 500, want: 500},
		{name: "no ceiling leaves it alone", raw: "7", def: 1, max: 0, want: 7},
		{name: "zero is invalid, not a default", raw: "0", def: 100, max: 500, wantErr: true},
		{name: "negative is invalid", raw: "-5", def: 100, max: 500, wantErr: true},
		{name: "text is invalid", raw: "many", def: 100, max: 500, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, rpcErr := adminEventIntParam(tc.raw, tc.def, tc.max, "limit")
			if tc.wantErr {
				if rpcErr == nil {
					t.Fatalf("expected an error, got %d", got)
				}
				return
			}
			if rpcErr != nil {
				t.Fatalf("unexpected error: %v", rpcErr)
			}
			if got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}
