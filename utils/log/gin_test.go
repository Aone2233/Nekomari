package logger

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestGinLoggerFormatsCompletedRequest(t *testing.T) {
	previous := defaultLogger
	var output bytes.Buffer
	defaultLogger = slog.New(NewConsoleHandler(&output, slog.LevelDebug))
	t.Cleanup(func() { defaultLogger = previous })

	router := gin.New()
	router.Use(GinLogger())
	router.POST("/api/clients/v2/rpc", func(c *gin.Context) { c.Status(http.StatusOK) })

	request := httptest.NewRequest(http.MethodPost, "/api/clients/v2/rpc?token=secret", nil)
	request.RemoteAddr = "8.148.73.139:12345"
	router.ServeHTTP(httptest.NewRecorder(), request)

	line := output.String()
	if !regexp.MustCompile(`(?:\x1b\[\d+m)?\[INFO/GIN\](?:\x1b\[0m)? 200 POST /api/clients/v2/rpc \| 8\.148\.73\.139 \| [^\r\n]+`).MatchString(line) {
		t.Fatalf("unexpected Gin log format %q", line)
	}
	if bytes.Contains([]byte(line), []byte("token=secret")) {
		t.Fatalf("Gin log must omit query string: %q", line)
	}
}

// A handler that gives up on a response it has begun must not have it ended as if it were
// complete. Any other panic is still answered.
func TestGinRecoveryPassesOnAnAbortedResponse(t *testing.T) {
	previous := defaultLogger
	var output bytes.Buffer
	defaultLogger = slog.New(NewConsoleHandler(&output, slog.LevelDebug))
	t.Cleanup(func() { defaultLogger = previous })

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(GinLogger(), GinRecovery())
	router.GET("/aborted", func(c *gin.Context) {
		_, _ = c.Writer.WriteString("half")
		c.Writer.Flush()
		panic(http.ErrAbortHandler)
	})
	router.GET("/broken", func(*gin.Context) { panic("a bug") })
	server := httptest.NewServer(router)
	defer server.Close()

	response, err := http.Get(server.URL + "/aborted")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if body, err := io.ReadAll(response.Body); string(body) != "half" || !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("aborted response: %q, %v", body, err)
	}
	broken, err := http.Get(server.URL + "/broken")
	if err != nil {
		t.Fatal(err)
	}
	broken.Body.Close()
	if broken.StatusCode != http.StatusInternalServerError {
		t.Errorf("a panic was answered with %d", broken.StatusCode)
	}

	server.Close() // waits for the handlers, which write to the log
	if log := output.String(); !strings.Contains(log, "200 GET /aborted") || strings.Count(log, "panic recovered") != 1 {
		t.Errorf("unexpected log:\n%s", log)
	}
}
