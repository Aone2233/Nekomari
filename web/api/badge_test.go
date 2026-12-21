package api

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Aone2233/nekomari/cmd/flags"
	"github.com/Aone2233/nekomari/pkg/rpc"
	"github.com/gin-gonic/gin"
)

func TestBadgeStateOrdering(t *testing.T) {
	cases := []struct {
		name        string
		online      bool
		maintenance bool
		wantValue   string
		wantColor   string
	}{
		// A scheduled window outranks connectivity: that is the case the badge
		// exists to explain, and "down" during planned work would be a false alarm.
		{"maintenance while connected", true, true, "maintenance", badgePalette.Maintenance},
		{"maintenance while offline", false, true, "maintenance", badgePalette.Maintenance},
		{"connected", true, false, "up", badgePalette.Up},
		{"not connected", false, false, "down", badgePalette.Down},
	}
	for _, c := range cases {
		value, color := badgeState(c.online, c.maintenance)
		if value != c.wantValue || color != c.wantColor {
			t.Errorf("%s: got (%q,%q), want (%q,%q)", c.name, value, color, c.wantValue, c.wantColor)
		}
	}
}

func TestBadgeLabelIsBoundedAndPrintable(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", "status"},
		{"   ", "status"},
		{"alpha", "alpha"},
		{"with\x00control\x07chars", "withcontrolchars"},
		{"  杭州机房  ", "杭州机房"},
		// 30 runes truncate to the ceiling rather than widening the badge without
		// bound, which would otherwise be attacker-controlled layout.
		{strings.Repeat("a", 30), strings.Repeat("a", badgeMaxLabelRunes)},
	}
	for _, c := range cases {
		if got := badgeLabel(c.raw); got != c.want {
			t.Errorf("badgeLabel(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

func TestRenderBadgeIsWellFormedXML(t *testing.T) {
	svg := renderBadge("alpha", "up", badgePalette.Up)

	decoder := xml.NewDecoder(strings.NewReader(svg))
	for {
		_, err := decoder.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("badge is not well-formed XML: %v\n%s", err, svg)
		}
	}
	if !strings.Contains(svg, `aria-label="alpha: up"`) {
		t.Fatalf("missing accessible label:\n%s", svg)
	}
	if !strings.Contains(svg, ">alpha<") || !strings.Contains(svg, ">up<") {
		t.Fatalf("missing visible text:\n%s", svg)
	}
}

// A label reaches an attribute and a text node; both have to survive a name that
// contains the characters XML reserves.
func TestRenderBadgeEscapesHostileLabel(t *testing.T) {
	svg := renderBadge(`a<b>&"c'`, "down", badgePalette.Down)

	if strings.Contains(svg, "<b>") || strings.Contains(svg, `&"c`) {
		t.Fatalf("reserved characters were not escaped:\n%s", svg)
	}
	decoder := xml.NewDecoder(strings.NewReader(svg))
	for {
		_, err := decoder.Token()
		if err != nil {
			if err.Error() == "EOF" {
				return
			}
			t.Fatalf("escaped badge is not well-formed: %v\n%s", err, svg)
		}
	}
}

func TestRenderBadgeWidthFollowsText(t *testing.T) {
	short := renderBadge("a", "up", badgePalette.Up)
	long := renderBadge("a-much-longer-label", "up", badgePalette.Up)
	if badgeTextWidth("a-much-longer-label") <= badgeTextWidth("a") {
		t.Fatal("width estimator does not grow with the label")
	}
	if len(long) <= len(short) {
		t.Fatal("longer label produced a shorter document")
	}
	// Wide runes must not be measured as ASCII, or a CJK label gets clipped.
	if badgeTextWidth("杭州") <= badgeTextWidth("ab") {
		t.Fatal("wide runes must measure wider than ASCII")
	}
}

func TestBadgeHandlerServesAnSVGForAnUnknownNode(t *testing.T) {
	// The handler reads the node table, so it needs a database. Pin it to memory:
	// the package-relative default would create ./data/komari.db inside the source
	// tree, and a test must not leave an artifact in the repository.
	previousType, previousFile := flags.DatabaseType, flags.DatabaseFile
	flags.DatabaseType = flags.DatabaseTypeSQLite
	flags.DatabaseFile = "file:badge-test?mode=memory&cache=shared"
	t.Cleanup(func() { flags.DatabaseType, flags.DatabaseFile = previousType, previousFile })

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/badge/does-not-exist/status.svg", nil)
	c.Params = gin.Params{{Key: "uuid", Value: "does-not-exist"}}
	// Set the principal explicitly: fall through to IdentifyPrincipal and it reads
	// the configuration database, which a badge has no business opening.
	SetPrincipal(c, rpc.NewAnonymousPrincipal())

	Badge(c)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: an embed must degrade to n/a, not to a broken image", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "image/svg+xml") {
		t.Fatalf("Content-Type = %q", got)
	}
	if body := recorder.Body.String(); !strings.Contains(body, ">n/a<") || !strings.Contains(body, ">status<") {
		t.Fatalf("unknown node did not render the n/a badge:\n%s", body)
	}
	if got := recorder.Header().Get("Cache-Control"); !strings.Contains(got, "max-age") {
		t.Fatalf("Cache-Control = %q, a badge is scraped by every page view", got)
	}
}
