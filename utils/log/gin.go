package logger

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// GinLogger records completed requests. Query values are intentionally omitted
// because they commonly contain credentials or other sensitive data.
func GinLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		defer logRequest(c, start) // also if the handler aborts the response
		c.Next()
	}
}

func logRequest(c *gin.Context, start time.Time) {
	message := fmt.Sprintf("%d %s %s | %s | %s",
		c.Writer.Status(), c.Request.Method, c.Request.URL.Path, c.ClientIP(), time.Since(start))
	if len(c.Errors) > 0 {
		message += " | " + c.Errors.String()
	}

	switch {
	case c.Writer.Status() >= 500:
		Error("gin", message)
	case c.Writer.Status() >= 400:
		Warn("gin", message)
	default:
		Info("gin", message)
	}
}

// GinRecovery answers a panic with status 500. http.ErrAbortHandler is passed on: a handler
// panics with it to have net/http break off a response that cannot be completed, and
// recovering would end that response as if nothing were missing.
func GinRecovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if err := recover(); err != nil {
				if err == http.ErrAbortHandler {
					panic(err)
				}
				Error("http", "panic recovered",
					"error", fmt.Sprint(err),
					"method", c.Request.Method,
					"path", c.Request.URL.Path,
				)
				c.AbortWithStatus(500)
			}
		}()
		c.Next()
	}
}
