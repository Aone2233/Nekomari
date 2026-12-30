package plugin

import (
	"fmt"
	"slices"

	"github.com/gin-gonic/gin"
)

// pluginRoute is an address that a loaded plugin answers.
type pluginRoute struct {
	short   string
	method  string
	path    string
	handler gin.HandlerFunc
}

// bind makes inst answer method and path until it is unloaded. It is called from the
// plugin's own event loop during script evaluation and takes the manager lock itself.
// The critical section is short and never waits on the event loop, so no lock cycle is
// possible.
func (m *Manager) bind(inst *Instance, method, path string, handler gin.HandlerFunc) error {
	short := inst.info.Short
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.instances[short] != inst {
		return fmt.Errorf("plugin %q is not loaded", short)
	}
	if m.engine == nil {
		return fmt.Errorf("plugin manager has no HTTP engine")
	}
	route := pluginRoute{short: short, method: method, path: path, handler: handler}
	routes := slices.Clone(m.routes)
	at := slices.IndexFunc(routes, func(r pluginRoute) bool { return r.method == method && r.path == path })
	switch {
	case at < 0:
		routes = append(routes, route)
	case routes[at].short == short:
		routes[at] = route
	default:
		return fmt.Errorf("%s %s already belongs to plugin %q", method, path, routes[at].short)
	}
	if err := m.setRoutesLocked(routes); err != nil {
		return fmt.Errorf("register route %s %s: %w", method, path, err)
	}
	return nil
}

// dropRoutesLocked takes the routes of one plugin away. From then on the panel answers
// their addresses as if the plugin had never been there. The caller must hold the
// manager write lock.
func (m *Manager) dropRoutesLocked(short string) {
	kept := slices.DeleteFunc(slices.Clone(m.routes), func(r pluginRoute) bool { return r.short == short })
	if len(kept) < len(m.routes) {
		_ = m.setRoutesLocked(kept) // routes that got along do so without the others
	}
}

// setRoutesLocked replaces the routes of all plugins. gin has no lock around its routes,
// so the panel's engine must not get any while it serves requests. Plugins have an engine
// of their own in front of it, which is built anew for every change and never changes
// afterwards; a request that is under way stays with the one it started in. The caller
// must hold the manager write lock.
func (m *Manager) setRoutesLocked(routes []pluginRoute) error {
	var front *gin.Engine
	if len(routes) > 0 {
		var err error
		if front, err = frontEngine(m.engine, m.engineOptions, routes); err != nil {
			return err
		}
	}
	m.routes = routes
	m.front.Store(front)
	return nil
}

// frontEngine returns an engine that answers the routes of plugins, behind the panel's
// middleware, and passes everything else on to the panel. It knows the panel's own
// addresses too, so that gin chooses between both as if they were in one engine: it
// refuses an address that the panel has, and a plugin's wildcard comes after it.
func frontEngine(panel *gin.Engine, options []gin.OptionFunc, routes []pluginRoute) (front *gin.Engine, err error) {
	defer func() {
		if r := recover(); r != nil { // how gin refuses a route
			front, err = nil, fmt.Errorf("%v", r)
		}
	}()
	front = gin.New()
	_ = front.SetTrustedProxies(nil) // gin trusts everyone unless the options say otherwise
	front.With(options...)

	toPanel := func(c *gin.Context) {
		panel.ServeHTTP(c.Writer, c.Request)
		c.Writer.WriteHeaderNow() // or gin adds a text of its own to an empty 404
	}
	front.NoRoute(toPanel)
	for _, route := range panel.Routes() {
		front.Handle(route.Method, route.Path, toPanel)
	}
	plugins := front.Group("/", panel.Handlers...)
	for _, route := range routes {
		plugins.Handle(route.method, route.path, route.handler)
	}
	return front, nil
}
