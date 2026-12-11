package monitoring

import (
	"strings"
	"testing"
)

const sep = string(rune(10))

func TestParseNvidiaQuery(t *testing.T) {
	single := "NVIDIA GeForce RTX 5070 Ti, 16303, 2202, 7, 31"
	infos, err := parseNvidiaQuery([]byte(single))
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 1 {
		t.Fatalf("got %d devices, want 1", len(infos))
	}
	got := infos[0]
	if got.Name != "NVIDIA GeForce RTX 5070 Ti" {
		t.Fatalf("name = %q", got.Name)
	}
	if got.MemoryTotal != 16303*1024*1024 || got.MemoryUsed != 2202*1024*1024 {
		t.Fatalf("memory not converted from MiB to bytes: %d / %d", got.MemoryTotal, got.MemoryUsed)
	}
	if got.Utilization != 7 || got.Temperature != 31 {
		t.Fatalf("utilization/temperature = %v / %v", got.Utilization, got.Temperature)
	}

	// Field padding and a trailing newline are part of the real output.
	padded := "  NVIDIA A100 ,  1 , 2 ,  3.5 , 40 "
	multi := padded + sep + "NVIDIA H100, 4, 5, 6, 41" + sep
	infos, err = parseNvidiaQuery([]byte(multi))
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != 2 || strings.TrimSpace(infos[0].Name) != "NVIDIA A100" || infos[0].Utilization != 3.5 {
		t.Fatalf("padded multi-device parse: %+v", infos)
	}
}

func TestParseNvidiaQueryRejectsUnusableOutput(t *testing.T) {
	cases := map[string]string{
		"no device":       "",
		"only whitespace": "   " + sep,
		"four fields":     "NVIDIA, 1, 2, 3",
		"missing name":    ", 1, 2, 3, 4",
		"na name":         "N/A, 1, 2, 3, 4",
		"na temperature":  "NVIDIA, 1, 2, 3, N/A",
		"not a number":    "NVIDIA, x, 2, 3, 4",
		"float memory":    "NVIDIA, 1.5, 2, 3, 4",
	}
	for name, out := range cases {
		if _, err := parseNvidiaQuery([]byte(out)); err == nil {
			t.Fatalf("%s: expected an error so the XML path is used", name)
		}
	}
}
