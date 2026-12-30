package managedconfig

import (
	"reflect"
	"testing"
)

// The admin pages save a selection as JSON text. The API answers with an array, which a
// client may send back as it got it.
func TestSelectionsAreReadInBothForms(t *testing.T) {
	for _, value := range []any{`["a","b"]`, []string{"a", "b"}, []any{"a", "b"}} {
		if got := NodeIDs(value); !reflect.DeepEqual(got, []string{"a", "b"}) {
			t.Errorf("NodeIDs(%#v) = %v", value, got)
		}
	}
	for _, value := range []any{`[1,2]`, []uint{1, 2}, []any{float64(1), float64(2)}} {
		if got := PingTaskIDs(value); !reflect.DeepEqual(got, []uint{1, 2}) {
			t.Errorf("PingTaskIDs(%#v) = %v", value, got)
		}
	}
	for _, value := range []any{nil, "", "text", `{"a":1}`, true, map[string]any{}, []any{true}, []any{-1.5}, func() {}} {
		if nodes, tasks := NodeIDs(value), PingTaskIDs(value); len(nodes) != 0 || len(tasks) != 0 {
			t.Errorf("%#v is no selection, got %v and %v", value, nodes, tasks)
		}
	}
}
