package jsonrpc

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/config"
	"github.com/Aone2233/nekomari/internal/dbcache"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/internal/sharelink"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"gorm.io/gorm"
)

// setPrivateSite also starts the metric store, which the public settings read from.
func setPrivateSite(t *testing.T, private bool) {
	t.Helper()
	previous, _ := config.GetAs[bool](config.PrivateSiteKey, false)
	previousDSN, _ := config.GetAs[string](metricstore.MetricDBDSNKey, "")
	if err := config.SetMany(map[string]any{
		config.PrivateSiteKey: private, metricstore.MetricDBDSNKey: filepath.Join(t.TempDir(), "metrics.db"),
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = metricstore.CloseStoreContext(context.Background())
		_ = config.SetMany(map[string]any{config.PrivateSiteKey: previous, metricstore.MetricDBDSNKey: previousDSN})
	})
	if err := metricstore.InitializeStore(); err != nil {
		t.Fatal(err)
	}
}

// callAs calls method for principal. share is what becomes of the share link key, and calls is
// how often it was looked at.
func callAs(principal *rpc.Principal, method string, share error) (response *rpc.JsonRpcResponse, calls int) {
	meta := &rpc.ContextMeta{Principal: principal, CheckTempShare: func() error { calls++; return share }}
	response = Dispatch(context.Background(), meta, rpc.NewRequest(1, method, nil))
	return response, calls
}

// A wrong key costs its address a try, and browsers send old ones with every request. So the
// key is looked at only where the answer depends on it.
func TestShareKeyIsLookedAtOnlyWhereItMatters(t *testing.T) {
	wrong := &sharelink.RefusedError{}
	for _, tc := range []struct {
		name      string
		private   bool
		principal *rpc.Principal
		method    string
		calls     int
	}{
		{"visitor of a private site", true, rpc.NewAnonymousPrincipal(), "public:getNodesInformation", 1},
		{"settings of a private site", true, rpc.NewAnonymousPrincipal(), "public:getPublicSettings", 1},
		{"what the login page needs", true, rpc.NewAnonymousPrincipal(), "public:getVersion", 0},
		{"signed in", true, rpc.PrincipalFromRole(rpc.RoleAdmin), "public:getNodesInformation", 0},
		{"visitor of a public site", false, rpc.NewAnonymousPrincipal(), "public:getNodesInformation", 0},
		{"settings of a public site", false, rpc.NewAnonymousPrincipal(), "public:getPublicSettings", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setPrivateSite(t, tc.private)
			if _, calls := callAs(tc.principal, tc.method, wrong); calls != tc.calls {
				t.Fatalf("the key was looked at %d times, want %d", calls, tc.calls)
			}
		})
	}
}

func TestPrivateSiteAnswersEachOutcomeOfAShareKey(t *testing.T) {
	setPrivateSite(t, true)
	visitor := rpc.NewAnonymousPrincipal()
	for _, tc := range []struct {
		name  string
		share error
		code  int // of the error, 0 if there is none
	}{
		{"right", nil, 0},
		{"wrong", &sharelink.RefusedError{}, rpc.PermissionDenied},
		{"throttled", &sharelink.RefusedError{RetryAfter: 30}, rpc.ResourceExhausted},
		{"unknown", errors.New("database is locked"), rpc.InternalError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response, _ := callAs(visitor, "public:getNodesInformation", tc.share)
			code := 0
			if response.Error != nil {
				code = response.Error.Code
			}
			if code != tc.code {
				t.Fatalf("answer %+v, want code %d", response.Error, tc.code)
			}
			if code == rpc.ResourceExhausted {
				if data, ok := response.Error.Data.(*sharelink.RefusedError); !ok || data.RetryAfter != 30 {
					t.Fatalf("data %+v does not say how long to wait", response.Error.Data)
				}
			}

			// The login page needs these settings, so they are answered in every case. Only the
			// right key makes the site look public.
			response, _ = callAs(visitor, "public:getPublicSettings", tc.share)
			settings, ok := response.Result.(map[string]any)
			if response.Error != nil || !ok || settings["private_site"] != (tc.share != nil) {
				t.Fatalf("public settings: %+v, private_site %v", response.Error, settings["private_site"])
			}
		})
	}
	// Calls from inside the panel have no key.
	if response := OnInternalRequest(context.Background(), rpc.RoleGuest, "public:getNodesInformation", nil); response.Error == nil || response.Error.Code != rpc.PermissionDenied {
		t.Fatalf("a guest without a key was answered with %+v", response)
	}
}

// A site is not public because one read of its setting failed, and must not become so.
func TestPrivateSiteStaysClosedWhenItsSettingCannotBeRead(t *testing.T) {
	setPrivateSite(t, true)
	const name = "test:private-site-fault"
	queries := dbcore.GetDBInstance().Callback().Query()
	failing := true
	if err := queries.Before("gorm:query").Register(name, func(tx *gorm.DB) {
		if failing && tx.Statement.Table == "configs" {
			failing = false
			_ = tx.AddError(errors.New("database is locked"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = queries.Remove(name) })
	dbcache.InvalidateAll()

	for i, code := range []int{rpc.InternalError, rpc.PermissionDenied, rpc.PermissionDenied} {
		response, _ := callAs(rpc.NewAnonymousPrincipal(), "public:getNodesInformation", &sharelink.RefusedError{})
		if response.Error == nil || response.Error.Code != code {
			t.Fatalf("call %d: %+v, want code %d", i+1, response.Error, code)
		}
	}
}
