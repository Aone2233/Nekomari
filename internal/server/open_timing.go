package server

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

func timePanelOpening(c *gin.Context) {
	if c.Request.Method != http.MethodGet || c.Request.Header.Get("Upgrade") != "" {
		return
	}
	switch c.Request.URL.Path {
	case "/", "/admin", "/admin/", "/api/me", "/api/public":
	default:
		return
	}
	writer := &openingWriter{ResponseWriter: c.Writer, start: time.Now()}
	c.Writer = writer
	c.Next()
	writer.record()
}

type openingWriter struct {
	gin.ResponseWriter
	start time.Time
	done  bool
}

func (writer *openingWriter) record() {
	if writer.done || writer.Written() {
		return
	}
	writer.done = true
	for _, value := range writer.Header().Values("Cache-Control") {
		if strings.ContainsRune(value, '"') {
			continue
		}
		for _, directive := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(directive), "no-store") {
				duration := strconv.FormatFloat(float64(time.Since(writer.start))/float64(time.Millisecond), 'f', 3, 64)
				writer.Header().Add("Server-Timing", "nekomari-app;dur="+duration)
				return
			}
		}
	}
}

func (writer *openingWriter) Unwrap() http.ResponseWriter { return writer.ResponseWriter }

func (writer *openingWriter) WriteHeaderNow() {
	writer.record()
	writer.ResponseWriter.WriteHeaderNow()
}

func (writer *openingWriter) Write(data []byte) (int, error) {
	writer.record()
	return writer.ResponseWriter.Write(data)
}

func (writer *openingWriter) WriteString(text string) (int, error) {
	writer.record()
	return writer.ResponseWriter.WriteString(text)
}

func (writer *openingWriter) Flush() {
	writer.record()
	writer.ResponseWriter.Flush()
}
