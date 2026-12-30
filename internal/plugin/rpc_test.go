package plugin

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Aone2233/nekomari/pkg/rpc"
)

func TestRPCResults(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", `{"timeout":5}`, `function load() {
		const methods = {
			value: () => ({ a: [1, "b", null] }),
			nothing: () => {},
			later: async (params) => { await new Promise((resolve) => setTimeout(resolve, 1)); return params.x + 1; },
			throws: () => { throw Object.assign(new Error("no"), { code: -32050, data: { why: "x" } }); },
			rejects: async () => { await null; throw Object.assign(new Error("no"), { code: -32050, data: { why: "x" } }); },
			rejectsText: () => Promise.reject("just text"),
			nan: () => NaN,
			cycle: () => { const value = {}; value.self = value; return value; },
			never: () => new Promise(() => {}),
		};
		for (const [name, method] of Object.entries(methods)) server.registerRPC("plugin:test-" + name, method);
	}`)
	for name, want := range map[string]string{
		"value":   `{"a":[1,"b",null]}`,
		"nothing": `null`,
		"later":   `2`,
		"throws":  `-32050 no {"why":"x"}`,
		"rejects": `-32050 no {"why":"x"}`,
	} {
		if got := callRPC(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	// What JSON cannot say is an error, not an answer without a result.
	for name, want := range map[string]string{"rejectsText": "just text", "nan": "NaN", "cycle": "-32603 "} {
		if got := callRPC(name); !strings.HasPrefix(got, "-32603 ") || !strings.Contains(got, want) {
			t.Errorf("%s: %s, want an internal error with %q", name, got, want)
		}
	}

	// A call that is under way ends with its plugin.
	answer := make(chan string, 1)
	go func() { answer <- callRPC("never") }()
	time.Sleep(50 * time.Millisecond)
	start := time.Now()
	if err := SetEnabled("demo", false, false); err != nil {
		t.Fatal(err)
	}
	if got := <-answer; !strings.Contains(got, "closed") || time.Since(start) > 2*time.Second {
		t.Errorf("call under way: %s after %v", got, time.Since(start))
	}
}

func callRPC(name string) string {
	response := rpc.CallWithContext(rpc.NewContextWithMeta(nil, &rpc.ContextMeta{Permission: rpc.RoleAdmin}), nil, "plugin:test-"+name, map[string]any{"x": 1})
	if response.Error != nil {
		data, _ := json.Marshal(response.Error.Data)
		return fmt.Sprintf("%d %s %s", response.Error.Code, response.Error.Message, data)
	}
	data, err := json.Marshal(response.Result)
	if err != nil {
		return err.Error()
	}
	return string(data)
}

// Encoding a map that a script changes at the same time ends the whole process.
func TestRPCResultBelongsToTheCaller(t *testing.T) {
	newEngine(t)
	startPlugin(t, "demo", `{"timeout":5}`, `
		let config;
		function load() {
			server.registerRPC("plugin:test-config", () => config);
			server.getConfig().then((loaded) => {
				config = loaded;
				for (let i = 0; i < 2000; i++) config["key" + i] = i;
				console.log("ready");
				setInterval(() => { for (let i = 0; i < 2000; i++) { delete config["key" + i]; config["key" + i] = i; } }, 0);
			});
		}`)
	waitForLog(t, "demo", "ready")
	for range 30 {
		if got := callRPC("config"); !strings.Contains(got, `"key1999":1999`) {
			t.Fatalf("%.200s", got)
		}
	}
}
