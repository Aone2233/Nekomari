package plugin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/pkg/jsruntime"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/dop251/goja"
)

// registerRPC registers a plugin-owned RPC method. The handler is a
// JavaScript function receiving the JSON-RPC params and returning the result
// (or throwing an Error with optional code/data). Called from the plugin's
// own event loop during script evaluation; it takes the manager lock itself.
func (m *Manager) registerRPC(short, method string, handler goja.Callable) error {
	method = strings.TrimSpace(method)
	if method == "" || strings.HasPrefix(method, "rpc.") {
		return fmt.Errorf("invalid RPC method name %q", method)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	inst, ok := m.instances[short]
	if !ok {
		return fmt.Errorf("plugin %q is not loaded", short)
	}
	inst.mu.Lock()
	if inst.rpcMethods == nil {
		inst.rpcMethods = make(map[string]goja.Callable)
	}
	if _, exists := inst.rpcMethods[method]; exists {
		inst.mu.Unlock()
		return nil // already registered in this load
	}
	inst.rpcMethods[method] = handler
	inst.mu.Unlock()
	if err := rpc.Register(method, m.rpcHandler(short, method)); err != nil {
		inst.mu.Lock()
		delete(inst.rpcMethods, method)
		inst.mu.Unlock()
		return err
	}
	return nil
}

// rpcHandler bridges one registered RPC call into the plugin event loop.
func (m *Manager) rpcHandler(short, method string) rpc.Handler {
	return func(ctx context.Context, req *rpc.JsonRpcRequest) (any, *rpc.JsonRpcError) {
		inst := m.instanceFor(short)
		if inst == nil {
			return nil, &rpc.JsonRpcError{Code: rpc.Unavailable, Message: fmt.Sprintf("plugin %q is not loaded", short)}
		}
		inst.mu.RLock()
		handler := inst.rpcMethods[method]
		host := inst.host
		alive := inst.runtime != nil
		inst.mu.RUnlock()
		if !alive || handler == nil || host == nil {
			return nil, &rpc.JsonRpcError{Code: rpc.MethodNotFound, Message: "method not found", Data: method}
		}

		type answer struct {
			result any
			err    *rpc.JsonRpcError
		}
		answers := make(chan answer, 1)
		reply := func(result any, err *rpc.JsonRpcError) {
			select {
			case answers <- answer{result, err}:
			default: // already answered
			}
		}
		// The caller keeps its parameters, and may be another plugin.
		params, err := normalizeRPCValue(req.Params)
		if err != nil {
			return nil, &rpc.JsonRpcError{Code: rpc.InvalidParams, Message: err.Error()}
		}
		closed := &rpc.JsonRpcError{Code: rpc.Unavailable, Message: "plugin runtime is closed"}
		queued := host.RunOnLoop(func(vm *goja.Runtime) {
			_ = host.RunJob(vm, "plugin rpc "+method, func() error {
				value, callErr := handler(goja.Undefined(), vm.ToValue(params))
				if callErr != nil {
					reply(nil, jsErrorToRPCError(callErr))
					return nil // error is captured, do not double-report
				}
				host.Settle(vm, value, func(value goja.Value, err error) {
					if err != nil {
						reply(nil, jsErrorToRPCError(err))
						return
					}
					result, err := plainJSValue(value)
					if err != nil {
						reply(nil, &rpc.JsonRpcError{Code: rpc.InternalError, Message: err.Error()})
						return
					}
					reply(result, nil)
				})
				return nil
			})
		})
		if !queued {
			return nil, closed
		}
		timer := time.NewTimer(host.Timeout())
		defer timer.Stop()
		select {
		case got := <-answers:
			return got.result, got.err
		case <-host.Closed():
			return nil, closed
		case <-ctx.Done():
			return nil, &rpc.JsonRpcError{Code: rpc.Cancelled, Message: ctx.Err().Error()}
		case <-timer.C:
			return nil, &rpc.JsonRpcError{Code: rpc.DeadlineExceeded, Message: "plugin RPC handler timed out"}
		}
	}
}

// plainJSValue turns a script's value into plain JSON data before it leaves the event
// loop. An exported object may still be the one the script goes on using, and encoding
// it on another goroutine while the script changes it ends the whole process. Values
// that JSON does not know, such as NaN, functions and cycles, become an error here
// instead of an empty response later.
func plainJSValue(value goja.Value) (result any, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			result = nil
			err = fmt.Errorf("export JavaScript value: %v", recovered)
		}
	}()
	if value == nil {
		return nil, nil
	}
	return normalizeRPCValue(value.Export())
}

// jsErrorToRPCError converts a JavaScript error, thrown or used to reject a
// promise, into a JSON-RPC error, honoring optional code/data properties.
func jsErrorToRPCError(err error) *rpc.JsonRpcError {
	code := rpc.InternalError
	message := err.Error()
	var data any
	var thrown goja.Value
	var exception *goja.Exception
	var rejection *jsruntime.RejectionError
	if errors.As(err, &exception) {
		thrown = exception.Value()
	} else if errors.As(err, &rejection) {
		thrown = rejection.Reason
	}
	if obj, ok := thrown.(*goja.Object); ok {
		if value := obj.Get("code"); value != nil && !goja.IsUndefined(value) {
			if n := value.ToInteger(); n != 0 {
				code = int(n)
			}
		}
		if value := obj.Get("message"); value != nil && !goja.IsUndefined(value) && value.String() != "" {
			message = value.String()
		}
		if value := obj.Get("data"); value != nil && !goja.IsUndefined(value) {
			if plain, err := plainJSValue(value); err == nil {
				data = plain
			}
		}
	}
	return &rpc.JsonRpcError{Code: code, Message: message, Data: data}
}
