package server

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestPanelOpeningTiming(t *testing.T) {
	for _, test := range []struct {
		path, cache, method, upgrade string
		timed                        bool
	}{
		{"/", "private, no-store", "GET", "", true},
		{"/admin", "no-store", "GET", "", true},
		{"/admin/", "no-store", "GET", "", true},
		{"/api/public", "NO-STORE", "GET", "", true},
		{"/api/me", "no-store", "GET", "", true},
		{"/", "public, max-age=60", "GET", "", false},
		{"/admin", "", "GET", "", false},
		{"/admin", `private="A, no-store, B"`, "GET", "", false},
		{"/api/me", "no-store", "HEAD", "", false},
		{"/api/public", "no-store", "POST", "", false},
		{"/api/me", "no-store", "GET", "websocket", false},
		{"/admin/assets/app.js", "no-store", "GET", "", false},
		{"/api/admin/client/list", "no-store", "GET", "", false},
	} {
		t.Run(test.method+test.path+"/"+test.cache+test.upgrade, func(t *testing.T) {
			router := gin.New()
			router.Use(timePanelOpening)
			router.Handle(test.method, test.path, func(ctx *gin.Context) {
				ctx.Header("Cache-Control", test.cache)
				ctx.Header("Server-Timing", "proxy;dur=12")
				ctx.Status(http.StatusAccepted)
			})
			response := httptest.NewRecorder()
			request := httptest.NewRequest(test.method, test.path, nil)
			request.Header.Set("Upgrade", test.upgrade)
			router.ServeHTTP(response, request)
			headers := response.Result().Header
			values := headers.Values("Server-Timing")
			if response.Code != http.StatusAccepted || headers.Get("Cache-Control") != test.cache || headers.Get("Timing-Allow-Origin") != "" || len(values) == 0 || values[0] != "proxy;dur=12" {
				t.Fatalf("response changed: %d %v", response.Code, headers)
			}
			if test.timed {
				if len(values) != 2 || !strings.HasPrefix(values[1], "nekomari-app;dur=") {
					t.Fatalf("missing timing: %q", values)
				}
			} else if len(values) != 1 {
				t.Fatalf("unexpected timing: %q", values)
			}
		})
	}
}

func TestPanelOpeningMeasuresFirstHeaderCommit(t *testing.T) {
	for _, mode := range []string{"bytes", "string", "flush", "explicit"} {
		t.Run(mode, func(t *testing.T) {
			router := gin.New()
			router.Use(timePanelOpening)
			router.GET("/api/me", func(ctx *gin.Context) {
				ctx.Status(http.StatusAccepted)
				ctx.Header("Cache-Control", "no-store")
				writer := ctx.Writer.(*openingWriter)
				writer.start = time.Now().Add(-2 * time.Second)
				switch mode {
				case "bytes":
					_, _ = writer.Write([]byte("first"))
				case "string":
					_, _ = writer.WriteString("first")
				case "flush":
					writer.Flush()
				case "explicit":
					writer.WriteHeaderNow()
				}
				writer.start = time.Now().Add(-time.Hour)
				_, _ = writer.WriteString("last")
			})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest("GET", "/api/me", nil))
			metrics := response.Result().Header.Values("Server-Timing")
			if len(metrics) != 1 || !strings.HasPrefix(metrics[0], "nekomari-app;dur=") {
				t.Fatalf("committed timing: %q", metrics)
			}
			millis, err := strconv.ParseFloat(strings.TrimPrefix(metrics[0], "nekomari-app;dur="), 64)
			if err != nil || millis < 2000 || millis >= float64(time.Hour.Milliseconds()) {
				t.Fatalf("wrong interval: %q", metrics)
			}
			wantBody := "last"
			if mode == "bytes" || mode == "string" {
				wantBody = "firstlast"
			}
			if response.Code != http.StatusAccepted || response.Body.String() != wantBody || (mode == "flush") != response.Flushed || len(response.Header().Values("Server-Timing")) != 1 {
				t.Fatalf("unexpected response: %+v", response)
			}
		})
	}
}
