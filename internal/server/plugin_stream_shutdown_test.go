package server

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/internal/lifecycle"
	"github.com/Aone2233/nekomari/internal/plugin"
	"github.com/gin-gonic/gin"
)

// The server waits for open requests before it stops, and a plugin's stream may never
// end by itself. Run in a child process because stopping the app is final.
func TestShutdownEndsPluginStreams(t *testing.T) {
	const childKey = "NEKOMARI_TEST_STREAM_SHUTDOWN"
	if os.Getenv(childKey) == "" {
		child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestShutdownEndsPluginStreams$")
		child.Env = append(os.Environ(), childKey+"=1")
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("shutdown with an open stream: %v\n%s", err, output)
		}
		return
	}

	plugin.DataDir, plugin.StorageDir = t.TempDir(), t.TempDir()
	// The panel does this too once its server has stopped. A loaded plugin keeps its folder
	// open, and Windows does not delete an open one.
	t.Cleanup(func() {
		if err := plugin.CloseAllContext(context.Background()); err != nil {
			t.Error(err)
		}
	})
	dir := filepath.Join(plugin.DataDir, "stream")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"komari-plugin.json": `{"name":"Stream","short":"stream","version":"1.0.0","permissions":{"allowRoutes":true}}`,
		"script.js":          `function load() { require("server").route("GET", "/stream", (req, res) => { res.streaming = true; res.write("x"); }); }`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := free.Addr().String()
	_ = free.Close()
	app := New(Options{ListenAddr: address})
	app.engine = gin.New()
	plugin.Init(app.engine)
	if err := plugin.SetEnabled("stream", true, true); err != nil {
		t.Fatal(err)
	}
	stopped := make(chan error, 1)
	go func() { stopped <- app.Run() }()

	var viewer *http.Response
	for attempt := 0; viewer == nil; attempt++ {
		if viewer, err = http.Get("http://" + address + "/stream"); err != nil && attempt > 100 {
			t.Fatal(err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer viewer.Body.Close()
	if _, err := io.ReadFull(viewer.Body, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	lifecycle.RequestRestart(lifecycle.RestartForBackupRestore)
	if err := <-stopped; !errors.Is(err, ErrRestartRequested) || time.Since(start) > httpShutdownTimeout/2 {
		t.Fatalf("stopped after %v: %v", time.Since(start), err)
	}
}
