package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/pkg/jsruntime"
	"github.com/Aone2233/nekomari/pkg/jsruntime/httpbody"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
	"github.com/gin-gonic/gin"
)

// registerServerModule registers the "server" native module for one plugin
// instance. The module exposes:
//
//	server.route(method, path, handler)   register an HTTP route on the host
//	                                      engine; handler receives (req, res)
//	                                      and must call res.end() to finish
//	server.static(path, dir, opts)        serve a folder from the plugin
//	                                      directory at a mount path; opts.spa
//	                                      makes unmatched paths fall back to
//	                                      index.html
//	server.hook(kind, fn)                 register a request or response hook;
//	                                      an optional "METHOD /path", "/path"
//	                                      or "/path/*" filter limits the hook
//	                                      to matching requests. The ws kinds
//	                                      (wsConnect / wsMessage / wsSend /
//	                                      wsClose) intercept WebSocket
//	                                      connections and frames on matching
//	                                      endpoints; they share the
//	                                      allowHooks permission and accept
//	                                      only path matchers
//	server.injectHTML(head, body)         register HTML fragments embedded
//	                                      into every text/html response:
//	                                      head before </head>, body before
//	                                      </body> (all pages, including the
//	                                      admin and terminal pages)
//	server.call(method, params...)        call a registered RPC method with
//	                                      admin authority; resolves to the RPC
//	                                      result or rejects with an Error
//	                                      carrying code/message/data
//	server.registerRPC(method, handler)   register a plugin-owned RPC method
//	server.getConfig()                    resolve the saved plugin configuration
//	server.cron(expr, fn)                 run fn on the plugin event loop each
//	                                      time the cron expression fires
//
// server.registerRPC, server.getConfig, server.cron and filesystem access
// confined to the plugin directory are always granted without a manifest
// declaration.
// server.route, server.hook, server.injectHTML and server.call require the
// allowRoutes, allowHooks, allowHTMLInject and allowSystemRPC permissions
// respectively; a missing permission fails at load time (route/hook/inject)
// or rejects the call.
//
// The host engine keeps a registered route slot after unload; see bind.
func (m *Manager) registerServerModule(host *jsruntime.Host, registry *require.Registry, inst *Instance) {
	registry.RegisterNativeModule("server", func(vm *goja.Runtime, module *goja.Object) {
		exports := vm.NewObject()
		_ = exports.Set("route", func(call goja.FunctionCall) goja.Value {
			method := strings.ToUpper(strings.TrimSpace(call.Argument(0).String()))
			path := call.Argument(1).String()
			handler, ok := goja.AssertFunction(call.Argument(2))
			if method == "" {
				panic(vm.NewTypeError("server.route requires an HTTP method"))
			}
			if path == "" || !strings.HasPrefix(path, "/") {
				panic(vm.NewTypeError("server.route requires a path starting with /"))
			}
			if !ok {
				panic(vm.NewTypeError("server.route requires a function handler"))
			}
			if !inst.info.Permissions.AllowRoutes {
				panic(vm.NewTypeError("server.route requires the \"route\" permission (allowRoutes)"))
			}
			if err := m.bind(inst, method, path, func(c *gin.Context) { m.serveRoute(c, inst, handler) }); err != nil {
				panic(vm.NewGoError(err))
			}
			return goja.Undefined()
		})
		_ = exports.Set("registerNotificationChannel", func(call goja.FunctionCall) goja.Value {
			id := strings.TrimSpace(call.Argument(0).String())
			handler, ok := goja.AssertFunction(call.Argument(2))
			if id == "" || !ok {
				panic(vm.NewTypeError("server.registerNotificationChannel requires an id and handler"))
			}
			raw, err := json.Marshal(call.Argument(1).Export())
			if err != nil {
				panic(vm.NewTypeError("invalid notification configuration"))
			}
			var cfg models.Configuration
			if err := json.Unmarshal(raw, &cfg); err != nil {
				panic(vm.NewTypeError("invalid notification configuration"))
			}
			if err := m.registerNotificationChannel(inst, id, cfg, handler, host); err != nil {
				panic(vm.NewGoError(err))
			}
			return goja.Undefined()
		})
		_ = exports.Set("static", func(call goja.FunctionCall) goja.Value {
			mount := strings.TrimSpace(call.Argument(0).String())
			mount = strings.TrimRight(mount, "/")
			dir := strings.TrimSpace(call.Argument(1).String())
			if mount == "" || mount == "/" || !strings.HasPrefix(mount, "/") {
				panic(vm.NewTypeError("server.static requires a mount path starting with / (and not \"/\")"))
			}
			if dir == "" {
				panic(vm.NewTypeError("server.static requires a folder name"))
			}
			if !filepath.IsLocal(dir) {
				panic(vm.NewTypeError("server.static folder must be a relative path inside the plugin directory"))
			}
			if !inst.info.Permissions.AllowRoutes {
				panic(vm.NewTypeError("server.static requires the \"route\" permission (allowRoutes)"))
			}
			var opts map[string]any
			if !goja.IsUndefined(call.Argument(2)) && !goja.IsNull(call.Argument(2)) {
				if err := vm.ExportTo(call.Argument(2), &opts); err != nil {
					panic(vm.NewTypeError("server.static options must be an object like { spa: true }"))
				}
			}
			spa := false
			if v, ok := opts["spa"]; ok {
				spa, _ = v.(bool)
			}
			if err := m.registerStatic(inst, mount, dir, spa); err != nil {
				panic(vm.NewGoError(err))
			}
			return goja.Undefined()
		})
		_ = exports.Set("call", func(call goja.FunctionCall) goja.Value {
			method := strings.TrimSpace(call.Argument(0).String())
			if method == "" {
				panic(vm.NewTypeError("server.call requires an RPC method name"))
			}
			promise, resolve, reject := vm.NewPromise()
			if !inst.info.Permissions.AllowSystemRPC {
				_ = reject(vm.NewGoError(errors.New("server.call requires the \"system RPC\" permission (allowSystemRPC)")))
				return vm.ToValue(promise)
			}
			params, err := callParams(call)
			if err != nil {
				_ = reject(vm.NewGoError(fmt.Errorf("server.call %s: %w", method, err)))
				return vm.ToValue(promise)
			}
			callCtx, done, ok := m.async.start()
			if !ok {
				_ = reject(vm.NewGoError(errors.New("server.call is unavailable during shutdown")))
				return vm.ToValue(promise)
			}
			if inst.changing.Load() {
				callCtx = context.WithValue(callCtx, changingKey{}, inst.info.Short)
			}
			go func() {
				defer done()
				meta := &rpc.ContextMeta{Permission: rpc.RoleAdmin, Principal: rpc.PrincipalFromRole(rpc.RoleAdmin)}
				ctx := rpc.NewContextWithMeta(callCtx, meta)
				resp := rpc.CallWithContext(ctx, nil, method, params)
				var result any
				var err error
				if resp.Error == nil {
					result, err = normalizeRPCValue(resp.Result)
				}
				host.RunOnLoop(func(vm *goja.Runtime) {
					_ = host.RunJob(vm, "server.call "+method, func() error {
						switch {
						case resp.Error != nil:
							return reject(jsRPCError(vm, resp.Error))
						case err != nil:
							return reject(vm.NewGoError(err))
						default:
							return resolve(result)
						}
					})
				})
			}()
			return vm.ToValue(promise)
		})
		_ = exports.Set("hook", func(call goja.FunctionCall) goja.Value {
			kind := strings.ToLower(strings.TrimSpace(call.Argument(0).String()))
			switch kind {
			case "request", "response", string(hookWSConnect), string(hookWSMessage), string(hookWSSend), string(hookWSClose):
				if !inst.info.Permissions.AllowHooks {
					panic(vm.NewTypeError("server.hook requires the \"hook\" permission (allowHooks)"))
				}
			default:
				panic(vm.NewTypeError("server.hook kind must be \"request\", \"response\", \"wsConnect\", \"wsMessage\", \"wsSend\" or \"wsClose\""))
			}
			// server.hook(kind, fn) or server.hook(kind, matcher, fn) where
			// matcher is "METHOD /path", "/path" or "/path/*". The ws kinds
			// only accept a path matcher: every upgrade is a GET request.
			fnValue := call.Argument(1)
			var matcher *hookMatcher
			if goja.IsString(fnValue) {
				parsed, err := parseHookMatcher(fnValue.String())
				if err != nil {
					panic(vm.NewTypeError(err.Error()))
				}
				if isWSHookKind(kind) && parsed.method != "" {
					panic(vm.NewTypeError("server.hook \"" + kind + "\" only accepts a path matcher like \"/api/*\""))
				}
				matcher = parsed
				fnValue = call.Argument(2)
			}
			fn, ok := goja.AssertFunction(fnValue)
			if !ok {
				panic(vm.NewTypeError("server.hook requires a function handler"))
			}
			m.registerHook(inst.info.Short, hookKind(kind), fn, matcher)
			return goja.Undefined()
		})
		_ = exports.Set("injectHTML", func(call goja.FunctionCall) goja.Value {
			if !inst.info.Permissions.AllowHTMLInject {
				panic(vm.NewTypeError("server.injectHTML requires the \"HTML inject\" permission (allowHTMLInject)"))
			}
			m.registerInject(inst.info.Short, call.Argument(0).String(), call.Argument(1).String())
			return goja.Undefined()
		})
		_ = exports.Set("cron", func(call goja.FunctionCall) goja.Value {
			spec := strings.TrimSpace(call.Argument(0).String())
			fn, ok := goja.AssertFunction(call.Argument(1))
			if spec == "" {
				panic(vm.NewTypeError("server.cron requires a cron expression"))
			}
			if !ok {
				panic(vm.NewTypeError("server.cron requires a function handler"))
			}
			if err := m.registerCron(inst, spec, fn); err != nil {
				panic(vm.NewGoError(err))
			}
			return goja.Undefined()
		})
		_ = exports.Set("registerRPC", func(call goja.FunctionCall) goja.Value {
			method := strings.TrimSpace(call.Argument(0).String())
			fn, ok := goja.AssertFunction(call.Argument(1))
			if method == "" {
				panic(vm.NewTypeError("server.registerRPC requires an RPC method name"))
			}
			if !ok {
				panic(vm.NewTypeError("server.registerRPC requires a function handler"))
			}
			if err := m.registerRPC(inst.info.Short, method, fn); err != nil {
				panic(vm.NewGoError(err))
			}
			return goja.Undefined()
		})
		_ = exports.Set("getConfig", func(call goja.FunctionCall) goja.Value {
			promise, resolve, reject := vm.NewPromise()
			_, done, ok := m.async.start()
			if !ok {
				_ = reject(vm.NewGoError(errors.New("server.getConfig is unavailable during shutdown")))
				return vm.ToValue(promise)
			}
			go func() {
				defer done()
				data, err := GetConfiguration(inst.info.Short)
				host.RunOnLoop(func(vm *goja.Runtime) {
					_ = host.RunJob(vm, "server.getConfig", func() error {
						if err != nil {
							return reject(vm.NewGoError(err))
						}
						return resolve(data)
					})
				})
			}()
			return vm.ToValue(promise)
		})
		_ = module.Set("exports", exports)
	})
}

// callParams converts JS arguments into JSON-RPC params: no params, a single value, or
// a positional array.
func callParams(call goja.FunctionCall) (any, error) {
	if len(call.Arguments) < 2 {
		return nil, nil
	}
	params := make([]any, 0, len(call.Arguments)-1)
	for _, argument := range call.Arguments[1:] {
		param, err := plainJSValue(argument)
		if err != nil {
			return nil, err
		}
		params = append(params, param)
	}
	if len(params) == 1 {
		return params[0], nil
	}
	return params, nil
}

func jsRPCError(vm *goja.Runtime, e *rpc.JsonRpcError) *goja.Object {
	obj := vm.NewGoError(fmt.Errorf("%s", e.Message))
	_ = obj.Set("code", e.Code)
	if e.Data != nil {
		_ = obj.Set("data", e.Data)
	}
	return obj
}

// normalizeRPCValue turns a value into what a JSON-RPC peer would have received. The
// result shares nothing with the original.
func normalizeRPCValue(value any) (any, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("serialize RPC value: %w", err)
	}

	var normalized any
	if err := json.Unmarshal(data, &normalized); err != nil {
		return nil, fmt.Errorf("decode RPC value: %w", err)
	}
	return normalized, nil
}

// bind makes inst answer method and path. The HTTP engine can add a route but not drop
// one, so a slot outlives its plugin. Until a loaded plugin, the same or another, claims
// it again, API paths get 404 and other paths what the panel shows without the plugin.
// bind is called from the plugin's own event loop during script evaluation and takes the
// manager lock itself. The critical section is short and never waits on the event loop,
// so no lock cycle is possible.
func (m *Manager) bind(inst *Instance, method, path string, handler gin.HandlerFunc) (err error) {
	short, key := inst.info.Short, method+" "+path
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.instances[short] != inst {
		return fmt.Errorf("plugin %q is not loaded", short)
	}
	if m.engine == nil {
		return fmt.Errorf("plugin manager has no HTTP engine")
	}
	owner, bound := m.routes[key]
	if other := m.instances[owner]; bound && owner != short && other != nil && other.handlerFor(key) != nil {
		return fmt.Errorf("%s already belongs to plugin %q", key, owner)
	}
	if !bound {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("register route %s: %v", key, r)
			}
		}()
		m.engine.Handle(method, path, m.serveSlot(key))
	}
	if m.routes == nil {
		m.routes = make(map[string]string)
	}
	m.routes[key] = short
	inst.mu.Lock()
	inst.handlers[key] = handler
	inst.mu.Unlock()
	return nil
}

// serveSlot passes a request to whichever loaded plugin holds the slot.
func (m *Manager) serveSlot(key string) gin.HandlerFunc {
	return func(c *gin.Context) {
		m.mu.RLock()
		inst, notFound := m.instances[m.routes[key]], m.notFound
		m.mu.RUnlock()
		if inst != nil {
			if handler := inst.handlerFor(key); handler != nil {
				handler(c)
				return
			}
		}
		c.Status(http.StatusNotFound)
		if !strings.HasPrefix(c.Request.URL.Path, "/api/") {
			for _, handler := range notFound {
				handler(c)
			}
		}
	}
}

func (inst *Instance) handlerFor(key string) gin.HandlerFunc {
	inst.mu.RLock()
	defer inst.mu.RUnlock()
	return inst.handlers[key]
}

// serveRoute hands one request to a script's route handler on the plugin event loop.
// The handler receives (req, res); the response is written once res.end() runs or the
// runtime timeout elapses, or piece by piece when the script sets res.streaming.
func (m *Manager) serveRoute(c *gin.Context, inst *Instance, handler goja.Callable) {
	inst.mu.RLock()
	host := inst.host
	alive := inst.runtime != nil
	inst.mu.RUnlock()
	if !alive || host == nil {
		c.Status(http.StatusNotFound)
		return
	}
	limit := inst.info.Permissions.MaxHTTPBodyBytes
	if limit < 1 {
		limit = defaultMaxHTTPBodyBytes
	}
	body, err := httpbody.ReadAll(c.Request.Body, limit)
	if err != nil {
		c.Status(http.StatusRequestEntityTooLarge)
		_, _ = c.Writer.WriteString(err.Error())
		return
	}

	// The script may get its turn, or still be busy, after this function has returned.
	// By then gin has given c to another request, with another user's identity.
	request := c.Copy()
	short, name := inst.info.Short, "route "+c.Request.Method+" "+c.FullPath()
	res := newRouteResponse(host.Timeout(), inst.stopping)
	queued := host.RunOnLoop(func(vm *goja.Runtime) {
		if res.refused.Load() {
			return // the client was told that it failed
		}
		err := host.RunJob(vm, "plugin "+name+" of "+short, func() error {
			result, err := handler(goja.Undefined(), routeRequest(vm, request, body), res.object(vm))
			if err != nil {
				return err
			}
			host.Settle(vm, result, func(_ goja.Value, err error) {
				if err != nil {
					m.logLine(short, name+" failed: "+err.Error())
					res.fail()
				}
			})
			return nil
		})
		if err != nil {
			res.fail()
		}
	})
	if !queued {
		c.Status(http.StatusServiceUnavailable)
		return
	}
	res.send(c, host, m.streamsEnd())
}

// registerStatic serves a folder from the plugin directory at a mount path. Requests to
// the mount path get its index.html, requests below it the matching file. With spa
// enabled, any unmatched path (including directories without an index.html) falls back
// to index.html so client-side routers work.
func (m *Manager) registerStatic(inst *Instance, mount, dir string, spa bool) error {
	absDir := filepath.Join(inst.dir, dir)
	if !withinDir(absDir, inst.dir) {
		return fmt.Errorf("static folder %q must be inside the plugin directory", dir)
	}
	if fi, err := os.Stat(absDir); err != nil || !fi.IsDir() {
		return fmt.Errorf("static folder %q does not exist", dir)
	}
	handler := func(c *gin.Context) {
		name := strings.TrimPrefix(strings.TrimPrefix(c.Request.URL.Path, mount), "/")
		file, _, err := openInside(inst.info.Short, dir, name)
		if err != nil && spa {
			file, _, err = openInside(inst.info.Short, dir, "index.html")
		}
		if err != nil {
			c.Status(http.StatusNotFound)
			return
		}
		defer file.Close()
		serveOpened(c.Writer, c.Request, file)
	}
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		for _, path := range []string{mount, mount + "/*filepath"} {
			if err := m.bind(inst, method, path, handler); err != nil {
				return fmt.Errorf("register static %s: %w", mount, err)
			}
		}
	}
	return nil
}
