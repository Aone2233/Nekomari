package plugin

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/gin-gonic/gin"
)

const allowInject = `{"allowHTMLInject":true,"timeout":5}`

func getPage(handler http.Handler, tag string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// A browser that kept a page must not keep it across a change of the plugins.
func TestInjectedPageHasItsOwnCacheTag(t *testing.T) {
	const page, tag = "<html><head></head><body></body></html>", `"panel"`
	engine := newEngine(t)
	engine.GET("/", func(c *gin.Context) {
		c.Header("ETag", tag)
		if c.GetHeader("If-None-Match") == tag {
			c.Status(http.StatusNotModified)
			return
		}
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(page))
	})
	handler := HTMLInjectHandler(WrapHandler(engine))
	startPlugin(t, "demo", allowInject, `function load() { server.injectHTML("<i></i>", ""); }`)
	enabled := getPage(handler, tag)
	if want := "<html><head><i></i></head><body></body></html>"; enabled.Code != http.StatusOK || enabled.Body.String() != want {
		t.Fatalf("after enabling: %d %q", enabled.Code, enabled.Body.String())
	}
	injectedTag := enabled.Header().Get("ETag")
	if injectedTag == "" || injectedTag == tag {
		t.Errorf("ETag of the injected page: %q", injectedTag)
	}
	if again := getPage(handler, injectedTag); again.Code != http.StatusNotModified || again.Body.Len() != 0 {
		t.Errorf("unchanged page: %d with %d bytes", again.Code, again.Body.Len())
	}
	if err := SetEnabled("demo", false, false); err != nil {
		t.Fatal(err)
	}
	if disabled := getPage(handler, injectedTag); disabled.Code != http.StatusOK || disabled.Body.String() != page {
		t.Errorf("after disabling: %d %q", disabled.Code, disabled.Body.String())
	}
}

func TestInjectIntoPages(t *testing.T) {
	compress := func(text string) string {
		var out bytes.Buffer
		writer := gzip.NewWriter(&out)
		_, _ = writer.Write([]byte(text))
		_ = writer.Close()
		return out.String()
	}
	const plain = "<html><head></head><body></body></html>"
	const injected = "<html><head><!-- </body> --></head><body><b></b></body></html>"
	newEngine(t)
	startPlugin(t, "demo", allowInject, `function load() { server.injectHTML("<!-- </body> -->", "<b></b>"); }`)
	for name, tt := range map[string]struct {
		header http.Header
		status int
		page   string
		want   string
	}{
		"plain":             {nil, 200, plain, injected},
		"error page":        {nil, 404, plain, injected},
		"compressed":        {http.Header{"Content-Encoding": {"gzip"}}, 200, compress(plain), injected},
		"other compression": {http.Header{"Content-Encoding": {"br"}}, 200, plain, plain},
		"broken gzip":       {http.Header{"Content-Encoding": {"gzip"}}, 200, plain, plain},
		"part of a page":    {http.Header{"Content-Range": {"bytes 0-38/100"}}, 206, plain, plain},
		"download":          {http.Header{"Content-Disposition": {`attachment; filename="page.html"`}}, 200, plain, plain},
		"upper case":        {nil, 200, "<HEAD></HEAD><BODY></BODY>", "<HEAD><!-- </body> --></HEAD><BODY><b></b></BODY>"},
		"no head, no body":  {nil, 200, "<html>text</html>", "<!-- </body> --><html>text<b></b></html>"},
		// These grow or shrink when they are lowercased, which must not move the place.
		"letters": {nil, 200, "<head><title>\u0130stanbul \u212a \u023a\u023a\u023a</title></head><body></body>",
			"<head><title>\u0130stanbul \u212a \u023a\u023a\u023a</title><!-- </body> --></head><body><b></b></body>"},
		"script that names the tag": {nil, 200, `<head></head><body><script>x = "</body>";</script></body>`,
			`<head><!-- </body> --></head><body><script>x = "</body>";</script><b></b></body>`},
	} {
		handler := HTMLInjectHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			for key, values := range tt.header {
				w.Header()[key] = values
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Length", strconv.Itoa(len(tt.page)))
			w.WriteHeader(tt.status)
			_, _ = w.Write([]byte(tt.page))
		}))
		got := fetch(handler, "/")
		if got.Code != tt.status || got.Body.String() != tt.want {
			t.Errorf("%s: %d %q, want %q", name, got.Code, got.Body.String(), tt.want)
		}
		if length := got.Header().Get("Content-Length"); length != strconv.Itoa(len(tt.want)) {
			t.Errorf("%s: Content-Length %s for %d bytes", name, length, len(tt.want))
		}
		if encoding := got.Header().Get("Content-Encoding"); tt.want != tt.page && encoding != "" {
			t.Errorf("%s: the page is plain text and labelled %s", name, encoding)
		}
	}
}
