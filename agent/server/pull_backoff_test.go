package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestPullSuccessResetsBackoff(t *testing.T) {
	saved := *flags
	defer func() { *flags = saved }()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) != 7 {
			http.Error(w, "temporary outage", http.StatusServiceUnavailable)
			return
		}
		var request struct {
			ID string `json:"id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.ID == "" {
			t.Error("missing request ID")
			http.Error(w, "missing ID", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%q,"result":{"events":[]}}`, request.ID)
	}))
	defer server.Close()
	flags.Endpoint = server.URL
	flags.Token = "fixture"
	flags.DisableCompression = true
	for _, want := range [][]int{{1, 2, 3, 4, 5, 6, 1}, {1}} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		var got []int
		runV2PullLoop(ctx, func(n int) time.Duration {
			got = append(got, n)
			if len(got) == len(want) {
				cancel()
				return time.Hour
			}
			return 0
		})
		cancel()
		if !slices.Equal(got, want) {
			t.Fatalf("pull backoff sequence = %v, want %v", got, want)
		}
	}
}
