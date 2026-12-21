package api

// badge.go
//
// GET /api/badge/:uuid/status.svg renders one node's current state as an
// embeddable shields-style SVG, for a README, a blog post or a status page.
//
// 它只画"当前状态"，不画可用率。这不是省事：`internal/sla` 把 presence（节点
// 有没有上报）与 availability（任务有没有丢包）分成两件事，前者明确不叫可用率
// —— 一个停止上报的节点 presence 掉到 0，但它没有"丢包证据"，把它写成 99.9%
// 或 0% 都是编出来的数字。要百分比请用 SLA 报表，它会把口径一起写出来。
//
// 未找到、隐藏节点、以及游标不存在的节点一律渲染 "n/a" 而不是 404：README 里
// 的错误图片比一个灰色的 n/a 更糟，而 404 也会让"节点改名了"看起来像"站点挂
// 了"。

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Aone2233/nekomari/database/clients"
	"github.com/Aone2233/nekomari/utils/notifier"
	agent_runtime "github.com/Aone2233/nekomari/web/agent"
	"github.com/gin-gonic/gin"
)

const (
	badgeMaxLabelRunes = 24
	badgeCacheSeconds  = 30
)

// badgePalette is the shields.io flat palette, so a badge sits next to a
// shields badge without looking foreign.
var badgePalette = struct {
	Label, Up, Down, Maintenance, Unknown string
}{
	Label:       "#555",
	Up:          "#2ea44f",
	Down:        "#d73a49",
	Maintenance: "#007ec6",
	Unknown:     "#9f9f9f",
}

// Badge serves GET /api/badge/:uuid/status.svg.
func Badge(c *gin.Context) {
	label := badgeLabel(c.Query("label"))
	uuid := c.Param("uuid")

	value, color := badgeUnknown(), badgePalette.Unknown
	if node, err := clients.GetClientByUUID(uuid); err == nil && node.UUID != "" {
		principal := GetPrincipal(c)
		if principal == nil {
			principal = IdentifyPrincipal(c)
		}
		// A hidden node is visible only to a caller that could already read it.
		// For everyone else the badge is indistinguishable from an unknown node,
		// which is the point: a badge must not confirm that a hidden node exists.
		if !node.Hidden || principal.CanReadPrivateNodes() {
			now := time.Now().UTC()
			value, color = badgeState(
				agent_runtime.IsAgentOnline(node.UUID),
				notifier.ActiveFor(now, node.UUID).Active)
		}
	}

	c.Header("Cache-Control", fmt.Sprintf("public, max-age=%d", badgeCacheSeconds))
	c.Header("Content-Type", "image/svg+xml; charset=utf-8")
	c.String(http.StatusOK, renderBadge(label, value, color))
}

func badgeUnknown() string { return "n/a" }

// badgeState maps the two facts the panel already tracks to one rendered state.
// Order matters: a scheduled maintenance window outranks connectivity, because
// that is exactly the case an operator wants the badge to explain.
func badgeState(online, maintenance bool) (string, string) {
	if maintenance {
		return "maintenance", badgePalette.Maintenance
	}
	if online {
		return "up", badgePalette.Up
	}
	return "down", badgePalette.Down
}

// badgeLabel keeps the left side bounded and printable. It is operator-supplied
// text that ends up inside an XML document, so it is validated here rather than
// relied on to be escaped later.
func badgeLabel(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "status"
	}
	var b strings.Builder
	count := 0
	for _, r := range raw {
		if count >= badgeMaxLabelRunes {
			break
		}
		if r < 0x20 || r == 0x7f {
			continue
		}
		b.WriteRune(r)
		count++
	}
	if b.Len() == 0 {
		return "status"
	}
	return b.String()
}

// renderBadge draws the two-tone flat badge. Width is estimated from the text
// because an SVG badge has no layout engine to ask; Verdana 11px averages about
// 7px per ASCII rune and 12px per wide (CJK) rune.
func renderBadge(label, value, color string) string {
	labelWidth := badgeTextWidth(label) + 10
	valueWidth := badgeTextWidth(value) + 10
	total := labelWidth + valueWidth

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s">`,
		total, escapeBadgeXML(label), escapeBadgeXML(value))
	b.WriteString("\n")
	fmt.Fprintf(&b, "<title>%s: %s</title>\n", escapeBadgeXML(label), escapeBadgeXML(value))
	b.WriteString(`<linearGradient id="s" x2="0" y2="100%"><stop offset="0" stop-color="#bbb" stop-opacity=".1"/><stop offset="1" stop-opacity=".1"/></linearGradient>` + "\n")
	fmt.Fprintf(&b, `<clipPath id="r"><rect width="%d" height="20" rx="3" fill="#fff"/></clipPath>`+"\n", total)
	b.WriteString(`<g clip-path="url(#r)">` + "\n")
	fmt.Fprintf(&b, `<rect width="%d" height="20" fill="%s"/>`+"\n", labelWidth, badgePalette.Label)
	fmt.Fprintf(&b, `<rect x="%d" width="%d" height="20" fill="%s"/>`+"\n", labelWidth, valueWidth, color)
	fmt.Fprintf(&b, `<rect width="%d" height="20" fill="url(#s)"/>`+"\n", total)
	b.WriteString("</g>\n")
	b.WriteString(`<g fill="#fff" text-anchor="middle" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" font-size="11">` + "\n")
	fmt.Fprintf(&b, `<text x="%d" y="14">%s</text>`+"\n", labelWidth/2, escapeBadgeXML(label))
	fmt.Fprintf(&b, `<text x="%d" y="14">%s</text>`+"\n", labelWidth+valueWidth/2, escapeBadgeXML(value))
	b.WriteString("</g>\n</svg>\n")
	return b.String()
}

func badgeTextWidth(text string) int {
	width := 0
	for _, r := range text {
		if r > 0x2e80 {
			width += 12
			continue
		}
		width += 7
	}
	return width
}

// escapeBadgeXML escapes the five XML entities. The label reaches an attribute
// and a text node, so the quote characters matter as much as the angle brackets.
func escapeBadgeXML(text string) string {
	replacer := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"'", "&apos;",
	)
	return replacer.Replace(text)
}
