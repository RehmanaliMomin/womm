// Package ui renders womm's terminal output.
package ui

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Printer writes styled output.
type Printer struct {
	W     io.Writer
	Color bool
}

// New returns a printer that colors output only for terminals, honouring NO_COLOR.
func New(w io.Writer, noColor bool) *Printer {
	color := !noColor && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	if f, ok := w.(*os.File); ok {
		st, err := f.Stat()
		color = color && err == nil && st.Mode()&os.ModeCharDevice != 0
	} else {
		color = color && os.Getenv("WOMM_FORCE_COLOR") != ""
	}
	return &Printer{W: w, Color: color}
}

func (p *Printer) style(code, s string) string {
	if !p.Color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

// Bold styles s bold.
func (p *Printer) Bold(s string) string { return p.style("1", s) }

// Dim styles s dim.
func (p *Printer) Dim(s string) string { return p.style("2", s) }

// Green colors s green.
func (p *Printer) Green(s string) string { return p.style("32", s) }

// Red colors s red.
func (p *Printer) Red(s string) string { return p.style("31", s) }

// Yellow colors s yellow.
func (p *Printer) Yellow(s string) string { return p.style("33", s) }

// Cyan colors s cyan.
func (p *Printer) Cyan(s string) string { return p.style("36", s) }

// Magenta colors s magenta.
func (p *Printer) Magenta(s string) string { return p.style("35", s) }

// Printf writes formatted text.
func (p *Printer) Printf(format string, a ...any) { fmt.Fprintf(p.W, format, a...) }

// Println writes a line.
func (p *Printer) Println(a ...any) { fmt.Fprintln(p.W, a...) }

// Section prints a section heading.
func (p *Printer) Section(title string) {
	p.Println()
	p.Println(p.Bold(strings.ToUpper(title)))
}

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// Width is the display width of s, ignoring ANSI escapes.
func Width(s string) int { return utf8.RuneCountInString(ansiRe.ReplaceAllString(s, "")) }

// Pad right-pads s to n display columns.
func Pad(s string, n int) string {
	if w := Width(s); w < n {
		return s + strings.Repeat(" ", n-w)
	}
	return s
}

// Table prints rows with aligned columns (the last column is free-form).
func (p *Printer) Table(indent string, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	cols := 0
	for _, r := range rows {
		cols = max(cols, len(r))
	}
	widths := make([]int, cols)
	for _, r := range rows {
		for i, c := range r {
			if i < cols-1 {
				widths[i] = max(widths[i], Width(c))
			}
		}
	}
	for _, r := range rows {
		var b strings.Builder
		b.WriteString(indent)
		for i, c := range r {
			if i < len(r)-1 {
				b.WriteString(Pad(c, widths[i]))
				b.WriteString("  ")
			} else {
				b.WriteString(c)
			}
		}
		p.Println(strings.TrimRight(b.String(), " "))
	}
}
