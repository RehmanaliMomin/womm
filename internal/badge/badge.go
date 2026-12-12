// Package badge renders the "Certified Works On My Machine" README badge,
// either as a shields.io URL or as a self-contained SVG.
package badge

import (
	"fmt"
	"html"
	"net/url"
	"strings"
)

// RepoURL is where the badge links to.
const RepoURL = "https://github.com/RehmanaliMomin/womm"

// Style selects the badge wording.
type Style string

// Badge styles.
const (
	// Certified: the project ships a womm-generated environment (or verify passed).
	Certified Style = "certified"
	// Classic: the honest, uncertified original.
	Classic Style = "classic"
)

// Badge is one badge's text and color.
type Badge struct {
	Label, Message, Color string
}

// For returns the badge for a style.
func For(s Style) Badge {
	if s == Classic {
		return Badge{Label: "works on", Message: "my machine™", Color: "dfb317"}
	}
	return Badge{Label: "certified", Message: "works on my machine™", Color: "4c1"}
}

func shieldsEscape(s string) string {
	s = strings.ReplaceAll(s, "-", "--")
	s = strings.ReplaceAll(s, "_", "__")
	return url.PathEscape(s)
}

// ShieldsURL returns a shields.io static badge URL.
func ShieldsURL(b Badge) string {
	return fmt.Sprintf("https://img.shields.io/badge/%s-%s-%s", shieldsEscape(b.Label), shieldsEscape(b.Message), b.Color)
}

// Markdown returns a README snippet. If svgPath is non-empty the snippet
// points at a local SVG instead of shields.io (no third-party request).
func Markdown(b Badge, svgPath string) string {
	src := ShieldsURL(b)
	if svgPath != "" {
		src = svgPath
	}
	return fmt.Sprintf("[![%s %s](%s)](%s)", titleCase(b.Label), titleCase(b.Message), src, RepoURL)
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// textWidth approximates Verdana 11px, which is what shields uses.
func textWidth(s string) int {
	w := 0.0
	for _, r := range s {
		switch {
		case strings.ContainsRune("iljI.,:;!|'", r):
			w += 3.5
		case strings.ContainsRune("mwMW", r):
			w += 10
		case r == ' ':
			w += 3.8
		case r >= 'A' && r <= 'Z':
			w += 7.5
		case r > 127:
			w += 9
		default:
			w += 6.6
		}
	}
	return int(w + 0.5)
}

// SVG renders a flat, self-contained badge (no external fonts or links).
func SVG(b Badge) string {
	lw := textWidth(b.Label) + 12
	mw := textWidth(b.Message) + 12
	total := lw + mw
	label := html.EscapeString(b.Label)
	msg := html.EscapeString(b.Message)
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%[1]d" height="20" role="img" aria-label="%[4]s: %[5]s">
  <title>%[4]s: %[5]s</title>
  <linearGradient id="s" x2="0" y2="100%%"><stop offset="0" stop-color="#bbb" stop-opacity=".1"/><stop offset="1" stop-opacity=".1"/></linearGradient>
  <clipPath id="r"><rect width="%[1]d" height="20" rx="3" fill="#fff"/></clipPath>
  <g clip-path="url(#r)">
    <rect width="%[2]d" height="20" fill="#555"/>
    <rect x="%[2]d" width="%[3]d" height="20" fill="#%[6]s"/>
    <rect width="%[1]d" height="20" fill="url(#s)"/>
  </g>
  <g fill="#fff" text-anchor="middle" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" font-size="11">
    <text x="%[7]d" y="15" fill="#010101" fill-opacity=".3">%[4]s</text>
    <text x="%[7]d" y="14">%[4]s</text>
    <text x="%[8]d" y="15" fill="#010101" fill-opacity=".3">%[5]s</text>
    <text x="%[8]d" y="14">%[5]s</text>
  </g>
</svg>
`, total, lw, mw, label, msg, b.Color, lw/2, lw+mw/2)
}
