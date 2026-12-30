package bridge

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/dop251/goja"
)

var promiseType = reflect.TypeOf((*goja.Promise)(nil))

// RejectionError carries the value a script's promise was rejected with. The value may
// only be used on the event loop, the text of the error anywhere.
type RejectionError struct {
	Reason goja.Value
	text   string
}

func (e *RejectionError) Error() string { return e.text }

// Settle reports the outcome of a value returned by a script function: at once for
// an ordinary value, or when it settles for a promise. A promise that never settles
// reports nothing. done runs on the event loop, as Settle itself must.
func Settle(vm *goja.Runtime, value goja.Value, done func(goja.Value, error)) {
	if value == nil || value.ExportType() != promiseType {
		done(value, nil)
		return
	}
	then, ok := goja.AssertFunction(value.ToObject(vm).Get("then"))
	if !ok {
		done(nil, errors.New("JavaScript Promise has no callable then method"))
		return
	}
	onFulfilled := vm.ToValue(func(call goja.FunctionCall) goja.Value {
		done(call.Argument(0), nil)
		return goja.Undefined()
	})
	onRejected := vm.ToValue(func(call goja.FunctionCall) goja.Value {
		reason := call.Argument(0)
		done(nil, &RejectionError{Reason: reason, text: fmt.Sprintf("Promise rejected: %v", reason)})
		return goja.Undefined()
	})
	if _, err := then(value, onFulfilled, onRejected); err != nil {
		done(nil, fmt.Errorf("failed to observe Promise: %v", err))
	}
}
