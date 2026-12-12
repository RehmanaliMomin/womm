package badge

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestShieldsURL(t *testing.T) {
	got := ShieldsURL(For(Certified))
	want := "https://img.shields.io/badge/certified-works%20on%20my%20machine%E2%84%A2-4c1"
	if got != want {
		t.Fatalf("got %s", got)
	}
	if u := ShieldsURL(Badge{Label: "a-b", Message: "c_d", Color: "red"}); u != "https://img.shields.io/badge/a--b-c__d-red" {
		t.Fatalf("escaping: %s", u)
	}
}

func TestMarkdown(t *testing.T) {
	md := Markdown(For(Classic), "")
	if !strings.HasPrefix(md, "[![Works On My Machine™](https://img.shields.io/") || !strings.HasSuffix(md, "("+RepoURL+")") {
		t.Fatalf("md = %s", md)
	}
	if md := Markdown(For(Certified), "docs/womm.svg"); !strings.Contains(md, "(docs/womm.svg)") {
		t.Fatalf("md = %s", md)
	}
}

func TestSVGIsWellFormed(t *testing.T) {
	svg := SVG(For(Certified))
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		_, err := d.Token()
		if err != nil {
			if err.Error() == "EOF" {
				break
			}
			t.Fatalf("invalid SVG: %v\n%s", err, svg)
		}
	}
	if !strings.Contains(svg, "works on my machine™") {
		t.Fatal("missing text")
	}
}
