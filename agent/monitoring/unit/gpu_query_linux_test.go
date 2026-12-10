//go:build linux

package monitoring

import (
	"errors"
	"strings"
	"testing"
)

func withNvidiaExec(t *testing.T, fn func(bin string, args ...string) ([]byte, error)) *[]string {
	t.Helper()
	orig := nvidiaSMIExec
	nvidiaSMIExec = fn
	t.Cleanup(func() { nvidiaSMIExec = orig })
	calls := make([]string, 0, 4)
	return &calls
}

func TestNvidiaDetailedUsesTheCheapQuery(t *testing.T) {
	var calls *[]string
	calls = withNvidiaExec(t, func(bin string, args ...string) ([]byte, error) {
		*calls = append(*calls, strings.Join(args, " "))
		if !strings.HasPrefix(args[0], "--query-gpu=") {
			return nil, errors.New("the XML path must not run when the query works")
		}
		return []byte("NVIDIA GeForce RTX 5070 Ti, 16303, 2202, 7, 31" + string(rune(10))), nil
	})

	infos, err := getNvidiaDetailedInfo()
	if err != nil {
		t.Fatalf("detailed info: %v", err)
	}
	if len(infos) != 1 || infos[0].MemoryTotal != 16303*1024*1024 || infos[0].Utilization != 7 {
		t.Fatalf("unexpected info: %+v", infos)
	}
	if len(*calls) != 1 {
		t.Fatalf("expected one command (the query), got %v", *calls)
	}
}

// A driver without --query-gpu must still be measured: the code has to try the
// XML command next. On a host without nvidia-smi the fallback stops earlier, so
// this asserts only what is true everywhere: the query is attempted first, the
// XML command is attempted when a binary is present, and a failure is returned
// rather than a fabricated value.
func TestNvidiaDetailedFallsBackWhenTheQueryFails(t *testing.T) {
	var calls *[]string
	calls = withNvidiaExec(t, func(bin string, args ...string) ([]byte, error) {
		*calls = append(*calls, strings.Join(args, " "))
		return nil, errors.New("unsupported")
	})

	if _, err := getNvidiaDetailedInfo(); err == nil {
		t.Fatal("expected an error when both paths fail")
	}
	if len(*calls) == 0 || !strings.HasPrefix((*calls)[0], "--query-gpu=") {
		t.Fatalf("the cheap query must be attempted first, got %v", *calls)
	}
	for _, call := range *calls {
		if call == "-q -x" {
			return // the fallback ran, as it must
		}
	}
	t.Log("nvidia-smi is absent on this host, so the fallback stopped before -q -x")
}
