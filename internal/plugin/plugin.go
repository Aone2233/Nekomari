// Package plugin manages Komari plugins: ZIP packages with a
// komari-plugin.json manifest, mirroring the theme package format. A plugin
// runs in its own jsruntime instance confined to its data/plugin/<short>
// directory, plus its long-term data directory data/plugin-data/<short>
// exposed as __storageDir__ (which survives plugin updates), declares runtime
// permissions in its manifest, and receives the host-injected "server" module
// (server.route / server.call / server.hook, whose ws kinds can intercept
// WebSocket connections and frames). Plugins run with admin authority inside
// the system.
//
// Lifecycle: plugins are installed as directories under DataDir. The
// persisted state file (state.json) records which plugins are enabled, which
// permissions were approved, and the last load error. Enabled plugins are
// loaded at startup; a failed load auto-disables the plugin and keeps the
// error text visible through admin:listPlugins.
package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/scheduler"
	"github.com/Aone2233/nekomari/pkg/jsruntime"
	"github.com/Aone2233/nekomari/pkg/rpc"
	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/Aone2233/nekomari/web/connection"
	"github.com/dop251/goja"
	"github.com/dop251/goja_nodejs/require"
	"github.com/gin-gonic/gin"
)

// DataDir is the on-disk root for installed plugins, mirroring the theme
// directory layout. It is a variable so tests can redirect it.
var DataDir = "./data/plugin"

// StorageDir is the on-disk root for long-term plugin data. Each plugin gets
// StorageDir/<short>. The directory is confined into the plugin runtime as
// __storageDir__ and survives plugin reinstalls: update removes only
// DataDir/<short> (the code from the ZIP) while StorageDir/<short> persists.
// Deleting a plugin removes both.
var StorageDir = "./data/plugin-data"

const (
	manifestFile = "komari-plugin.json"
	defaultEntry = "script.js"

	defaultMaxHTTPBodyBytes int64 = 32 << 20
	defaultLogBufferSize          = 64 << 10

	stateFileName = "state.json"

	// unloadTimeout bounds one unload() hook. A plugin may give itself hours for its
	// own work, but the request that stops it has to come back.
	unloadTimeout = 30 * time.Second
	// shutdownUnloadTimeout leaves the other stores time to close within the server's
	// cleanup budget.
	shutdownUnloadTimeout = 10 * time.Second
)

// maxHookBufferBytes caps how much of a response the hook chain buffers
// for rewriting. Larger responses pass through to the client unmodified
// (see bufferedResponseWriter.Write), so the cap only decides how much memory
// one in-flight hooked response may pin: 2 MiB is enough for the panel's own
// JSON and HTML pages, while a plugin that needs to rewrite something larger
// (assets, downloads, streamed bodies) must use the streaming route, which is
// already forwarded without modification. It is a variable so tests can lower
// it, and the previous 32 MiB was high enough that a single hooked large
// response could hold two copies of it before the response left the process.
var maxHookBufferBytes = 2 << 20

// maxHTMLInjectBufferBytes caps how much of a text/html response the HTML
// injector buffers before injecting plugin fragments. Larger responses pass
// through unmodified; it is a variable so tests can lower it.
var maxHTMLInjectBufferBytes = 32 << 20

const (
	maxPluginArchiveFiles  = 10000
	maxPluginFileSize      = 128 << 20
	maxPluginExtractedSize = 512 << 20
	maxPluginManifestSize  = 1 << 20
)

// ErrPermissionApprovalRequired is returned when enabling a plugin whose
// declared permissions have not been approved, or changed since approval.
var ErrPermissionApprovalRequired = errors.New("plugin permissions require approval")

var errNotLoaded = errors.New("plugin is not loaded")

// ErrNotInstalled is returned when switching or deleting a plugin that is not installed.
var ErrNotInstalled = errors.New("plugin is not installed")

// Info describes one installed plugin for the admin surface.
type Info struct {
	models.Plugin
	Enabled   bool   `json:"enabled"`
	Running   bool   `json:"running"`
	LastError string `json:"last_error"`
}

// Manager owns the installed plugin set: load/unload lifecycle, persisted
// state, per-plugin logs, and the host engine used by server.route.
type Manager struct {
	mu           sync.RWMutex
	async        asyncCalls
	shutdownMu   sync.Mutex
	shutdownDone chan struct{}
	streamsInit  sync.Once
	streamsStop  sync.Once
	streams      chan struct{} // see streamsEnd
	engine       *gin.Engine
	notFound     []gin.HandlerFunc
	instances    map[string]*Instance
	routes       map[string]string // "METHOD path" of a gin slot -> plugin that claimed it last
	hooks        []*hookEntry      // http request/response hooks in registration order
	injects      []*injectEntry    // html head/body fragments in registration order

	stateMu sync.Mutex
	state   *State

	logsMu sync.Mutex
	logs   map[string]*LogBuffer

	opsMu sync.Mutex
	ops   map[string]*sync.Mutex // folded short -> held while the plugin is changed
}

// Instance is one loaded plugin runtime plus its host bindings.
type Instance struct {
	mu                   sync.RWMutex
	changing             atomic.Bool   // from the start of loading to the end of load(), and from unload() on
	stopping             chan struct{} // closed once the plugin is being unloaded
	stopOnce             sync.Once
	info                 models.Plugin
	dir                  string
	runtime              *jsruntime.Runtime
	host                 *jsruntime.Host
	handlers             map[string]gin.HandlerFunc // "METHOD path" -> route or static folder
	rpcMethods           map[string]goja.Callable   // registered RPC method -> JS handler
	cronJobs             []string                   // scheduler job names, removed on unload
	notificationChannels map[string]*pluginNotificationChannel
}

// global is the process-wide plugin manager.
var global = &Manager{
	instances: make(map[string]*Instance),
	routes:    make(map[string]string),
	logs:      make(map[string]*LogBuffer),
}

// Init wires the manager to the HTTP engine and into every WebSocket
// connection. It must be called before any plugin is loaded.
func Init(engine *gin.Engine) {
	global.mu.Lock()
	global.engine = engine
	global.routes = nil // the slots are part of an engine
	global.mu.Unlock()
	connection.SetFrameInterceptor(global)
}

// SetNotFound sets the handlers that answer a path without a route. A path whose plugin
// is gone goes to them, so that a plugin that took over the home page gives it back.
func SetNotFound(handlers ...gin.HandlerFunc) {
	global.mu.Lock()
	global.notFound = handlers
	global.mu.Unlock()
}

// LoadAll loads every installed plugin whose persisted state is enabled and
// approved. A failed load auto-disables the plugin, persists last_error and
// is returned joined so callers can log it without stopping startup.
func LoadAll() error {
	return global.loadAll()
}

// SetEnabled is the single switch entry point. Enabling a plugin whose
// declared permissions differ from the approved hash requires approved=true.
func SetEnabled(short string, enabled, approved bool) error {
	return global.setEnabled(short, enabled, approved)
}

// Reload unloads and loads an enabled plugin. The load hook completes before
// this function returns; a failed load is persisted as the plugin's last
// error and disables the plugin, matching the normal enable/startup path.
//
// It does nothing for a call that the plugin makes from its own load() or unload(), for
// example to save a setting: that hook would wait for a reload that waits for the hook.
func Reload(ctx context.Context, short string) error {
	if changing, _ := ctx.Value(changingKey{}).(string); changing == short {
		return nil
	}
	return global.reload(short)
}

// changingKey marks the context of a call that a plugin makes while it is being loaded or
// unloaded. The value is its short name.
type changingKey struct{}

// CloseAllContext starts unload once and joins it before fencing server.call.
// If a plugin ignores the deadline, later cleanups must not close its stores.
func CloseAllContext(ctx context.Context) error {
	return global.closeAllContext(ctx)
}

func (m *Manager) closeAllContext(ctx context.Context) error {
	if ctx == nil {
		return errors.New("plugin shutdown requires a context")
	}
	m.shutdownMu.Lock()
	if m.shutdownDone == nil {
		m.shutdownDone = make(chan struct{})
		go func() {
			defer close(m.shutdownDone)
			m.closeAll()
		}()
	}
	done := m.shutdownDone
	m.shutdownMu.Unlock()
	select {
	case <-done:
		return m.async.stop(ctx)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// EndStreams ends the responses that plugin routes are streaming. The server calls it
// when shutdown starts, because it waits for open requests and a stream may never end.
func EndStreams() {
	global.streamsEnd()
	global.streamsStop.Do(func() { close(global.streams) })
}

// streamsEnd is closed by EndStreams.
func (m *Manager) streamsEnd() <-chan struct{} {
	m.streamsInit.Do(func() { m.streams = make(chan struct{}) })
	return m.streams
}

// List returns the installed plugins with their enabled/running state.
func List() []Info {
	return global.list()
}

// ReplacesEnabled reports whether installing a package named short would replace
// an enabled plugin, so a handler can ask for authorization before it downloads.
// InstallZipAuthorized makes the binding check against the package's manifest.
func ReplacesEnabled(short string) bool {
	return global.stateStore().anyEnabled(short)
}

// GetLogs returns the bounded log buffer of one plugin.
func GetLogs(short string) string {
	return global.getLogs(short)
}

// Delete removes an installed plugin and its persisted state.
func Delete(short string) error {
	return global.delete(short)
}

// WrapHandler installs the plugin HTTP hook chain around the application
// handler. Request hooks run before the handler and may modify the request;
// response hooks run after the handler and may modify status/headers/body.
func WrapHandler(next http.Handler) http.Handler {
	return global.wrapHandler(next)
}

// HTMLInjectHandler installs plugin HTML injection around the application
// handler. Every text/html response is buffered and gets the fragments
// registered through server.injectHTML inserted before </head> and </body>;
// all other responses (JSON, assets, streams, downloads...) pass through to
// the client unmodified.
func HTMLInjectHandler(next http.Handler) http.Handler {
	return global.htmlInjectHandler(next)
}

func (m *Manager) stateStore() *State {
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	if m.state == nil || m.state.path != filepath.Join(DataDir, stateFileName) {
		m.state = openState(filepath.Join(DataDir, stateFileName))
	}
	return m.state
}

func (m *Manager) logStore(short string) *LogBuffer {
	m.logsMu.Lock()
	defer m.logsMu.Unlock()
	if m.logs == nil {
		m.logs = make(map[string]*LogBuffer)
	}
	buf := m.logs[short]
	if buf == nil {
		buf = newLogBuffer(defaultLogBufferSize)
		m.logs[short] = buf
	}
	return buf
}

func (m *Manager) getLogs(short string) string {
	m.logsMu.Lock()
	defer m.logsMu.Unlock()
	if m.logs == nil {
		return ""
	}
	buf := m.logs[short]
	if buf == nil {
		return ""
	}
	return buf.String()
}

// logLine adds one host message to a plugin's log.
func (m *Manager) logLine(short, text string) {
	_, _ = m.logStore(short).Write([]byte("[plugin] " + text + "\n"))
}

// watchPromise logs the rejection of a promise that nothing waits for. Without it an
// async callback fails silently, while the same error thrown at once is logged. It
// reports whether the value was final already.
func (m *Manager) watchPromise(host *jsruntime.Host, vm *goja.Runtime, short, what string, value goja.Value) (settled bool) {
	host.Settle(vm, value, func(_ goja.Value, err error) {
		settled = true
		if err != nil {
			m.logLine(short, what+" failed: "+err.Error())
		}
	})
	return settled
}

// lockPlugin serializes the operations that change one plugin, so two requests never
// load, replace or delete the same files at once. Short names are folded because they
// are one directory on a case-insensitive filesystem. Shutdown does not take it.
func (m *Manager) lockPlugin(short string) (unlock func()) {
	short = strings.ToLower(short)
	m.opsMu.Lock()
	if m.ops == nil {
		m.ops = make(map[string]*sync.Mutex)
	}
	op := m.ops[short]
	if op == nil {
		op = new(sync.Mutex)
		m.ops[short] = op
	}
	m.opsMu.Unlock()
	op.Lock()
	return op.Unlock
}

// markStopping releases the plugin's event loop from requests that are slow to take
// a streamed chunk, and tells streaming handlers that their response is over.
func (inst *Instance) markStopping() {
	inst.stopOnce.Do(func() { close(inst.stopping) })
}

func (m *Manager) instanceFor(short string) *Instance {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.instances[short]
}

// load runs a plugin inside its own jsruntime instance. The manager lock is
// only held while the instance map is mutated; script evaluation and the
// load() hook run without it so the plugin can call server.call (which takes
// a manager read lock through rpcHandler) without deadlocking. On failure the
// instance is dropped and its hooks and RPC methods are cleaned up.
func (m *Manager) load(short string) error {
	dir := filepath.Join(DataDir, short)
	info, err := readInstalled(short)
	if err != nil {
		return err
	}
	if err := CheckKomariVersion(info.Komari); err != nil {
		return err
	}
	script, err := os.ReadFile(filepath.Join(dir, info.Entry))
	if err != nil {
		return fmt.Errorf("read plugin entry %s: %w", info.Entry, err)
	}

	logs := m.logStore(short)
	logs.Reset()
	_, _ = logs.Write([]byte("[plugin] loading " + short + "\n"))

	inst := &Instance{info: info, dir: dir, stopping: make(chan struct{}), handlers: make(map[string]gin.HandlerFunc)}
	inst.changing.Store(true)
	m.mu.Lock()
	if _, ok := m.instances[short]; ok {
		m.mu.Unlock()
		return fmt.Errorf("plugin %q is already loaded", short)
	}
	m.instances[short] = inst
	m.mu.Unlock()

	storageDir := filepath.Join(StorageDir, short)
	if err := os.MkdirAll(storageDir, 0755); err != nil {
		m.dropInstance(short, inst)
		return fmt.Errorf("create plugin storage dir: %w", err)
	}

	opts := jsruntime.Options{
		BaseDir:             dir,
		StorageDir:          storageDir,
		NodeJS:              info.Permissions.Node,
		AllowExec:           info.Permissions.AllowExec,
		AllowListen:         info.Permissions.AllowListen,
		AllowAllFileAccess:  info.Permissions.AllowAllFileAccess,
		MaxHTTPBodyBytes:    info.Permissions.MaxHTTPBodyBytes,
		MaxChildOutputBytes: info.Permissions.MaxChildOutputBytes,
		Timeout:             time.Duration(info.Permissions.TimeoutSeconds) * time.Second,
		Console:             logs,
		OnCrash:             func(err error) { m.crashed(short, inst, err) },
		ConfigureHost: func(host *jsruntime.Host, registry *require.Registry) {
			inst.mu.Lock()
			inst.host = host
			inst.mu.Unlock()
			m.registerServerModule(host, registry, inst)
		},
	}
	rt, err := jsruntime.New(string(script), opts)
	if err != nil {
		m.dropInstance(short, inst)
		return fmt.Errorf("initialize plugin %q: %w", short, err)
	}
	inst.mu.Lock()
	inst.runtime = rt
	inst.mu.Unlock()

	if err := rt.CallHook("load", 0); err != nil {
		rt.Close()
		m.dropInstance(short, inst)
		return fmt.Errorf("plugin %q load() failed: %w", short, err)
	}
	inst.changing.Store(false)
	m.mu.Lock()
	stillLoaded := m.instances[short] == inst
	m.mu.Unlock()
	if !stillLoaded {
		// A concurrent unload claimed this instance while it was loading.
		rt.Close()
		return fmt.Errorf("plugin %q was unloaded while loading", short)
	}
	_, _ = logs.Write([]byte("[plugin] loaded " + short + "\n"))
	return nil
}

// dropInstance removes a failed load from the manager: it detaches the
// instance, unregisters its RPC methods, and clears its route slots and
// hooks. Gin route slots from the failed load stay inert, mirroring the
// unload behavior. The caller must not hold any Manager lock.
func (m *Manager) dropInstance(short string, inst *Instance) {
	inst.markStopping()
	m.unregisterNotificationChannels(inst)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.instances[short] != inst {
		return // replaced by a newer load or already unloaded
	}
	delete(m.instances, short)
	inst.mu.Lock()
	for method := range inst.rpcMethods {
		rpc.Unregister(method)
	}
	removeCronJobs(inst.cronJobs)
	inst.runtime = nil
	inst.host = nil
	clear(inst.handlers)
	clear(inst.rpcMethods)
	inst.cronJobs = nil
	inst.mu.Unlock()
	m.removeHooksLocked(short)
	m.removeInjectsLocked(short)
}

// removeCronJobs cancels and forgets the scheduler jobs of one plugin load.
// It runs with the instance lock held; scheduler.Remove only takes the
// scheduler's own lock, so no lock cycle is possible.
func removeCronJobs(names []string) {
	for _, name := range names {
		scheduler.Remove(name)
	}
}

// unload stops one plugin. The instance is claimed (removed from the map)
// under the manager lock, then the unload() hook runs without any lock so
// the script can still call other registered RPC methods. After the hook the
// remaining state is detached under the lock and the runtime is closed.
// Calls to server.call made from unload() itself are rejected with a clean
// "not loaded" error instead of deadlocking. The hook gets no longer than limit.
func (m *Manager) unload(short string, limit time.Duration) error {
	m.mu.Lock()
	inst, ok := m.instances[short]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("%w: %q", errNotLoaded, short)
	}
	delete(m.instances, short)
	m.mu.Unlock()
	inst.changing.Store(true)
	inst.markStopping()
	m.unregisterNotificationChannels(inst)

	inst.mu.RLock()
	rt := inst.runtime
	inst.mu.RUnlock()
	var unloadErr error
	if rt != nil {
		if err := rt.CallHook("unload", limit); err != nil {
			unloadErr = fmt.Errorf("plugin %q unload() failed: %w", short, err)
		}
	}
	m.mu.Lock()
	inst.mu.Lock()
	for method := range inst.rpcMethods {
		rpc.Unregister(method)
	}
	removeCronJobs(inst.cronJobs)
	inst.runtime = nil
	inst.host = nil
	clear(inst.handlers)
	clear(inst.rpcMethods)
	inst.cronJobs = nil
	inst.mu.Unlock()
	m.removeHooksLocked(short)
	m.removeInjectsLocked(short)
	m.mu.Unlock()
	if rt != nil {
		rt.Close()
	}
	m.logLine(short, "unloaded "+short)
	return unloadErr
}

// stop unloads a plugin that is about to be reloaded, replaced or deleted. A failing
// unload() hook does not call that off: the runtime is closed either way, and turning
// back here would leave a plugin that is enabled but not running.
func (m *Manager) stop(short string) {
	m.stopWithin(short, unloadTimeout)
}

func (m *Manager) stopWithin(short string, limit time.Duration) {
	if err := m.unload(short, limit); err != nil && !errors.Is(err, errNotLoaded) {
		m.logLine(short, err.Error())
		logger.Warn("plugin", err.Error())
	}
}

// crashed disables a plugin whose runtime ended itself, see jsruntime.Options.OnCrash.
// Left enabled, it would do nothing until the panel restarts and then crash again.
func (m *Manager) crashed(short string, inst *Instance, cause error) {
	defer m.lockPlugin(short)()
	if m.instanceFor(short) != inst {
		return // load() reported it already, or the plugin is being stopped
	}
	m.stop(short)
	st := m.stateStore().get(short)
	st.Enabled = false
	st.LastError = cause.Error()
	if err := m.stateStore().set(short, st); err != nil {
		logger.Warn("plugin", fmt.Sprintf("plugin %q crashed but will start again with the panel: %v", short, err))
	}
}

// closeAll unloads every plugin for the shutdown of the server. A failing unload() hook
// is logged and not reported: the server treats an error as a plugin that still runs,
// and would then keep back the report flush and a staged restore for no reason.
func (m *Manager) closeAll() {
	m.mu.RLock()
	shorts := make([]string, 0, len(m.instances))
	for short := range m.instances {
		shorts = append(shorts, short)
	}
	m.mu.RUnlock()
	var plugins sync.WaitGroup
	for _, short := range shorts {
		plugins.Go(func() { m.stopWithin(short, shutdownUnloadTimeout) })
	}
	plugins.Wait()
}

func (m *Manager) setEnabled(short string, enabled, approved bool) error {
	if !validShort(short) {
		return fmt.Errorf("%w: invalid plugin short %q", ErrNotInstalled, short)
	}
	defer m.lockPlugin(short)()
	if !enabled {
		return m.disable(short)
	}
	info, err := readInstalled(short)
	if err != nil {
		return err
	}
	st := m.stateStore().get(short)
	// Enabling a running plugin is idempotent. Re-running load() would fail with
	// "already loaded" and auto-disable it.
	if m.instanceFor(short) == nil {
		hash := approvalPermissionsHash(info.Permissions)
		if permissionsRequireApproval(info.Permissions) && st.ApprovedPermissionsHash != hash {
			if !approved {
				return ErrPermissionApprovalRequired
			}
			st.ApprovedPermissionsHash = hash
			if err := m.stateStore().set(short, st); err != nil {
				return err
			}
		}
		if err := m.load(short); err != nil {
			st.Enabled = false
			st.LastError = err.Error()
			return errors.Join(err, m.stateStore().set(short, st))
		}
	}
	st.Enabled = true
	st.LastError = ""
	if err := m.stateStore().set(short, st); err != nil {
		return fmt.Errorf("plugin %q is running but will not start with the panel: %w", short, err)
	}
	return nil
}

// disable stops a plugin. It saves the state before the unload() hook runs, because one
// that hangs must not leave the plugin enabled for the next start. The manifest is not
// needed, so a plugin with damaged files can still be stopped.
func (m *Manager) disable(short string) error {
	if m.instanceFor(short) == nil {
		if err := requireInstalled(short); err != nil {
			return err
		}
	}
	st := m.stateStore().get(short)
	st.Enabled = false
	saveErr := m.stateStore().set(short, st)
	if err := m.unload(short, unloadTimeout); err != nil && !errors.Is(err, errNotLoaded) {
		st.LastError = err.Error()
		saveErr = m.stateStore().set(short, st)
	}
	if saveErr != nil {
		return fmt.Errorf("plugin %q is stopped but may start again with the panel: %w", short, saveErr)
	}
	return nil
}

func (m *Manager) loadAll() error {
	finishInterruptedInstalls()
	entries, err := os.ReadDir(DataDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if err := m.stateStore().load(); err != nil {
		return err
	}
	var errs []error
	for _, entry := range entries {
		if entry.IsDir() {
			errs = append(errs, m.startIfEnabled(entry.Name()))
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) startIfEnabled(short string) error {
	defer m.lockPlugin(short)()
	if !m.stateStore().get(short).Enabled || m.instanceFor(short) != nil {
		return nil
	}
	return m.restartPlugin(short)
}

// restartPlugin loads an enabled plugin at startup, after a reload and after a
// reinstall. A failed load or a changed approval hash auto-disables the plugin and
// keeps the error visible. The caller holds the plugin's lock.
func (m *Manager) restartPlugin(short string) error {
	st := m.stateStore().get(short)
	info, err := readInstalled(short)
	if err == nil && permissionsRequireApproval(info.Permissions) &&
		st.ApprovedPermissionsHash != approvalPermissionsHash(info.Permissions) {
		err = ErrPermissionApprovalRequired
	}
	if err == nil {
		err = m.load(short)
	}
	if err != nil {
		st.Enabled = false
		st.LastError = err.Error()
		return fmt.Errorf("plugin %q: %w", short, errors.Join(err, m.stateStore().set(short, st)))
	}
	if st.LastError == "" {
		return nil
	}
	st.LastError = ""
	return m.stateStore().set(short, st)
}

func (m *Manager) reload(short string) error {
	defer m.lockPlugin(short)()
	if !m.stateStore().get(short).Enabled {
		return nil
	}
	m.stop(short)
	return m.restartPlugin(short)
}

func (m *Manager) list() []Info {
	entries, err := os.ReadDir(DataDir)
	if err != nil {
		return []Info{}
	}
	infos := make([]Info, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		short := entry.Name()
		info, err := readInstalled(short)
		if err != nil {
			continue // mirror the theme list: skip unreadable entries
		}
		st := m.stateStore().get(short)
		infos = append(infos, Info{
			Plugin:    info,
			Enabled:   st.Enabled,
			Running:   m.instanceFor(short) != nil,
			LastError: st.LastError,
		})
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].Short < infos[j].Short })
	return infos
}

// delete removes an installed plugin: it unloads the runtime, clears the persisted
// state and deletes the plugin's files, stored data and saved configuration.
func (m *Manager) delete(short string) error {
	if !validShort(short) {
		return fmt.Errorf("%w: invalid plugin short %q", ErrNotInstalled, short)
	}
	defer m.lockPlugin(short)()
	if m.instanceFor(short) == nil {
		if err := requireInstalled(short); err != nil {
			return err
		}
	}
	m.stop(short)
	// The state goes first. When a later step fails, what is left is a disabled plugin
	// that can be deleted again, not an approval waiting for the next package that
	// happens to use this name.
	if err := m.stateStore().delete(short); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(DataDir, short)); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(StorageDir, short)); err != nil {
		return err
	}
	if err := deleteConfiguration(short); err != nil {
		return err
	}
	m.logsMu.Lock()
	delete(m.logs, short)
	m.logsMu.Unlock()
	return nil
}

// requireInstalled reports ErrNotInstalled when the plugin has no directory.
func requireInstalled(short string) error {
	_, err := os.Stat(filepath.Join(DataDir, short))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %q", ErrNotInstalled, short)
	}
	return err
}

// Manifest returns the parsed manifest of an installed plugin.
func Manifest(short string) (models.Plugin, error) {
	return readInstalled(short)
}

// hooksOf returns a snapshot of the hooks with the given kind.
func (m *Manager) hooksOf(kind hookKind) []*hookEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	snapshot := make([]*hookEntry, 0, len(m.hooks))
	for _, hook := range m.hooks {
		if hook.kind == kind {
			snapshot = append(snapshot, hook)
		}
	}
	return snapshot
}

// registerHook appends a hook. Called from the plugin's own event loop
// during script evaluation; it takes the manager lock itself. matcher is
// nil for unfiltered hooks; the plugin-declared body limit is captured at
// registration so unloaded plugins never contribute a stale limit.
func (m *Manager) registerHook(short string, kind hookKind, fn goja.Callable, matcher *hookMatcher) {
	m.mu.Lock()
	defer m.mu.Unlock()
	inst := m.instances[short]
	if inst == nil {
		return
	}
	inst.mu.RLock()
	host := inst.host
	bodyLimit := inst.info.Permissions.MaxHTTPBodyBytes
	inst.mu.RUnlock()
	m.hooks = append(m.hooks, &hookEntry{short: short, kind: kind, fn: fn, host: host, matcher: matcher, bodyLimit: bodyLimit})
}

// removeHooksLocked drops all hooks of one plugin. The caller must hold the
// manager write lock.
func (m *Manager) removeHooksLocked(short string) {
	kept := m.hooks[:0]
	for _, hook := range m.hooks {
		if hook.short != short {
			kept = append(kept, hook)
		}
	}
	m.hooks = kept
}

// injectsSnapshot returns the registered HTML injection fragments in
// registration order.
func (m *Manager) injectsSnapshot() []*injectEntry {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]*injectEntry(nil), m.injects...)
}

// registerInject appends one plugin's HTML head/body fragments. Called from
// the plugin's own event loop during script evaluation; it takes the manager
// lock itself.
func (m *Manager) registerInject(short, head, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.instances[short] == nil {
		return
	}
	m.injects = append(m.injects, &injectEntry{short: short, head: head, body: body})
}

// removeInjectsLocked drops all injection fragments of one plugin. The
// caller must hold the manager write lock.
func (m *Manager) removeInjectsLocked(short string) {
	kept := m.injects[:0]
	for _, inject := range m.injects {
		if inject.short != short {
			kept = append(kept, inject)
		}
	}
	m.injects = kept
}

// validShort mirrors the theme short-name rule.
func validShort(short string) bool {
	if short == "" || short == "default" {
		return false
	}
	for _, r := range short {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// permissionsRequireApproval reports whether the manifest declares at least
// one approval-relevant capability. Plugins without dangerous capabilities
// (for example only declaring node modules, limits or the timeout) enable
// without an approval step.
func permissionsRequireApproval(p models.PluginPermissions) bool {
	return p.AllowSystemRPC || p.AllowRoutes || p.AllowHooks || p.AllowHTMLInject ||
		p.AllowExec || p.AllowListen || p.AllowAllFileAccess
}

// approvalPermissionsHash canonicalizes the approval-relevant permissions so
// approval can be compared across plugin upgrades. Runtime settings such as
// node modules, resource limits and the execution timeout are granted by
// default and do not participate in the approval hash.
func approvalPermissionsHash(p models.PluginPermissions) string {
	data, _ := json.Marshal(models.PluginPermissions{
		AllowSystemRPC:     p.AllowSystemRPC,
		AllowRoutes:        p.AllowRoutes,
		AllowHooks:         p.AllowHooks,
		AllowHTMLInject:    p.AllowHTMLInject,
		AllowExec:          p.AllowExec,
		AllowListen:        p.AllowListen,
		AllowAllFileAccess: p.AllowAllFileAccess,
	})
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:])
}
