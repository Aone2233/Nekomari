package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Aone2233/nekomari/internal/lifecycle"
	logger "github.com/Aone2233/nekomari/utils/log"
	"github.com/Aone2233/nekomari/web/api"
	publicapi "github.com/Aone2233/nekomari/web/api/public"
	frontendpublic "github.com/Aone2233/nekomari/web/public"
	"github.com/Aone2233/nekomari/web/security"
	"github.com/gin-gonic/gin"
)

type guideController interface {
	Activate()
	Deactivate()
	Register(*gin.Engine)
	Done() <-chan struct{}
}

type guideServerConfig struct {
	pagePath         string
	missingAPI       string
	logMessage       string
	requireIdentity  bool
	restrictedStatic bool
}

// runGuideServer hosts one temporary, narrowly scoped guide.
func (a *App) runGuideServer(controller guideController, cfg guideServerConfig) (bool, error) {
	controller.Activate()
	defer controller.Deactivate()
	if worker, ok := controller.(interface{ Quiesce(context.Context) error }); ok {
		a.guideWorker = worker
	}

	r := a.guideRouter(controller, cfg)
	server := newHTTPServer(a.listenAddr, r)
	a.engine = r
	a.server = server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(quit)
	serverErr := make(chan error, 1)
	logger.Infof("server", cfg.logMessage, a.listenAddr)
	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		return false, fmt.Errorf("listen in guide mode: %w", err)
	case <-quit:
		return false, a.Shutdown()
	case reason := <-lifecycle.RestartRequests():
		if err := a.Shutdown(); err != nil {
			return false, fmt.Errorf("cleanup before guide restart failed: %w", err)
		}
		return false, fmt.Errorf("%w: %s", ErrRestartRequested, reason)
	case <-controller.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			a.failHandoff(fmt.Errorf("guide HTTP shutdown was incomplete: %w", err))
			return false, fmt.Errorf("stop guide server: %w", err)
		}
		workerCtx, cancelWorker := context.WithTimeout(context.Background(), resourceCleanupTimeout)
		defer cancelWorker()
		if err := a.quiesceGuide(workerCtx); err != nil {
			a.failHandoff(fmt.Errorf("guide worker shutdown was incomplete: %w", err))
			return false, fmt.Errorf("stop guide work: %w", err)
		}
		a.server = nil
		a.engine = nil
		return true, nil
	}
}

// guideRouter deliberately constructs a new Gin engine for each mode so normal
// routes never leak into installation, upgrade, or recovery flows.
func (a *App) guideRouter(controller guideController, cfg guideServerConfig) *gin.Engine {
	r := gin.New()
	configureTrustedProxies(r)
	r.Use(logger.GinLogger(), logger.GinRecovery(), noStoreAPIResponses(), leadToGuide(cfg))
	if cfg.requireIdentity {
		cors := security.NewCorsController(a.settings.CorsOriginCheckEnabled, a.settings.CorsAllowedOrigins)
		r.Use(cors.Middleware(), api.IdentityMiddleware())
	}
	controller.Register(r)

	serveStatic := frontendpublic.Static
	if cfg.restrictedStatic {
		serveStatic = frontendpublic.StaticRestricted
	}
	serveStatic(r.Group("/"), func(handlers ...gin.HandlerFunc) {
		r.NoRoute(guideNoRoute(cfg.missingAPI, handlers))
	})
	return r
}

func noStoreAPIResponses() gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			c.Header("Cache-Control", "no-store")
		}
		c.Next()
	}
}

// leadToGuide redirects every page address to the guide. It is middleware because a
// NoRoute handler does not see the addresses the front end has routes for: /admin, what
// is below it and /terminal used to open the dashboard, whose API a guide does not have.
//
// A guide serves its own page and, if people sign in to it, the one that asks for the 2FA
// code of a provider sign-in.
func leadToGuide(cfg guideServerConfig) gin.HandlerFunc {
	served := []string{cfg.pagePath}
	if cfg.requireIdentity {
		served = append(served, publicapi.OAuthChallengePage)
	}
	return func(c *gin.Context) {
		requestPath := c.Request.URL.Path
		isPage := c.Request.Method == http.MethodGet && !strings.HasPrefix(requestPath, "/api") && path.Ext(requestPath) == ""
		if !isPage || slices.Contains(served, requestPath) {
			return
		}
		// The address belongs to the panel again as soon as the guide is done.
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusTemporaryRedirect, cfg.pagePath)
		c.Abort()
	}
}

func guideNoRoute(missingAPI string, handlers []gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			api.RespondError(c, http.StatusNotFound, missingAPI)
			return
		}
		for _, handler := range handlers {
			handler(c)
			if c.IsAborted() {
				return
			}
		}
	}
}
