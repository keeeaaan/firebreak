// Package ui holds Firebreak's tiny, dependency-free terminal styling layer.
// It degrades to plain ASCII when stdout is not a terminal or NO_COLOR is set.
package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Color controls whether ANSI escape sequences are emitted.
var Color = detectColor()

func detectColor() bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	if os.Getenv("FORCE_COLOR") != "" {
		return true
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

// Style wraps text in an ANSI SGR sequence when colour is enabled.
func Style(code, s string) string {
	if !Color || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func Bold(s string) string    { return Style("1", s) }
func Dim(s string) string     { return Style("2", s) }
func Red(s string) string     { return Style("31", s) }
func Green(s string) string   { return Style("32", s) }
func Yellow(s string) string  { return Style("33", s) }
func Blue(s string) string    { return Style("34", s) }
func Magenta(s string) string { return Style("35", s) }
func Cyan(s string) string    { return Style("36", s) }
func Orange(s string) string  { return Style("38;5;208", s) }
func Amber(s string) string   { return Style("38;5;214", s) }
func Grey(s string) string    { return Style("38;5;245", s) }

// Symbols. ASCII fallbacks are used when colour is disabled so logs stay clean.
func sym(colour, ascii string) string {
	if Color {
		return colour
	}
	return ascii
}

func OK(sym string) string {
	if !Color {
		return asciiSym["ok"]
	}
	return Green(sym)
}

var asciiSym = map[string]string{
	"ok": "OK", "fail": "X", "warn": "!", "bullet": "-", "arrow": "->",
	"info": "i", "root": "*", "dot": ".",
}

// GlyphOK / GlyphFail / GlyphWarn / GlyphArrow / GlyphBullet return styled glyphs.
func GlyphOK() string     { return sym("✓", asciiSym["ok"]) }
func GlyphFail() string   { return sym("✗", asciiSym["fail"]) }
func GlyphWarn() string   { return sym("!", asciiSym["warn"]) }
func GlyphArrow() string  { return sym("→", asciiSym["arrow"]) }
func GlyphBullet() string { return sym("•", asciiSym["bullet"]) }
func GlyphInfo() string   { return sym("ℹ", asciiSym["info"]) }

func pass(s string) string { return Green("  " + GlyphOK() + " " + s) }
func fail(s string) string { return Red("  " + GlyphFail() + " " + s) }

// Printf writes formatted text to w (stdout by default).
func Printf(format string, a ...any) { fmt.Fprintf(os.Stdout, format, a...) }

// Say prints a plain line.
func Say(format string, a ...any) { fmt.Fprintf(os.Stdout, format+"\n", a...) }

// Blank prints an empty line.
func Blank() { fmt.Fprintln(os.Stdout) }

// Good prints a green success line.
func Good(format string, a ...any) { fmt.Fprintln(os.Stdout, pass(fmt.Sprintf(format, a...))) }

// Bad prints a red failure line.
func Bad(format string, a ...any) { fmt.Fprintln(os.Stdout, fail(fmt.Sprintf(format, a...))) }

// Warn prints a yellow warning line.
func Warn(format string, a ...any) {
	body := fmt.Sprintf(format, a...)
	if Color {
		fmt.Fprintln(os.Stdout, "  "+Yellow("▲")+" "+body)
	} else {
		fmt.Fprintln(os.Stdout, "  ! "+body)
	}
}

// Note prints a dim informational line.
func Note(format string, a ...any) {
	fmt.Fprintln(os.Stdout, "  "+Dim(fmt.Sprintf(format, a...)))
}

// NoteTo prints a dim informational line to any writer (e.g. stderr for progress).
func NoteTo(w io.Writer, format string, a ...any) {
	fmt.Fprintln(w, "  "+Dim(fmt.Sprintf(format, a...)))
}

// Info prints an indented informational line with a cyan marker.
func Info(format string, a ...any) {
	body := fmt.Sprintf(format, a...)
	if Color {
		fmt.Fprintln(os.Stdout, "  "+Cyan("›")+" "+body)
	} else {
		fmt.Fprintln(os.Stdout, "  > "+body)
	}
}

// Section prints a bold section heading with a rule beneath it.
func Section(title string) {
	line := "  " + Bold(title)
	fmt.Fprintln(os.Stdout, " "+line)
	if Color {
		fmt.Fprintln(os.Stdout, "  "+Grey(strings.Repeat("─", min(len(title)+2, 64))))
	}
}

// Step prints a numbered phase heading.
func Step(n, total int, title string) {
	head := fmt.Sprintf("[%d/%d]", n, total)
	if Color {
		fmt.Fprintln(os.Stdout, "\n "+Bold(Orange(head))+" "+Bold(title))
	} else {
		fmt.Fprintln(os.Stdout, "\n "+head+" "+title)
	}
}

// KV prints an aligned key/value row.
func KV(w io.Writer, key, format string, a ...any) {
	fmt.Fprintf(w, "  %s %s\n", Dim(pad(key, 16)), fmt.Sprintf(format, a...))
}

func pad(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return s + strings.Repeat(" ", n-len(s))
}

const bannerArt = `███████╗██╗██████╗ ███████╗██████╗ ██████╗ ███████╗ █████╗ ██╗  ██╗
██╔════╝██║██╔══██╗██╔════╝██╔══██╗██╔══██╗██╔════╝██╔══██╗██║ ██╔╝
█████╗  ██║██████╔╝█████╗  ██████╔╝██████╔╝█████╗  ███████║█████╔╝ 
██╔══╝  ██║██╔══██╗██╔══╝  ██╔══██╗██╔══██╗██╔══╝  ██╔══██║██╔═██╗ 
██║     ██║██║  ██║███████╗██████╔╝██████╔╝███████╗██║  ██║██║  ██╗
╚═╝     ╚═╝╚═╝  ╚═╝╚══════╝╚═════╝ ╚═════╝ ╚══════╝╚═╝  ╚═╝╚═╝  ╚═╝`

const bannerPlain = `F I R E B R E A K`

// Banner prints the Firebreak wordmark with a warm gradient (fire -> amber).
func Banner() {
	Blank()
	if !Color {
		fmt.Fprintln(os.Stdout, "  "+bannerPlain)
		fmt.Fprintln(os.Stdout, "  Cut Fire OS loose from Amazon's telemetry.")
		Blank()
		return
	}
	grad := []string{"38;5;196", "38;5;202", "38;5;208", "38;5;214", "38;5;220"}
	for i, line := range strings.Split(bannerArt, "\n") {
		fmt.Fprintln(os.Stdout, "  "+Style(grad[i%len(grad)], line))
	}
	Blank()
	fmt.Fprintln(os.Stdout, "  "+Bold("Cut Fire OS loose from Amazon's telemetry."))
	fmt.Fprintln(os.Stdout, "  "+Grey("privacy-first · verification-first · open source · MIT"))
	Blank()
}

// Table prints rows in two aligned columns.
func Table(rows [][2]string) {
	if len(rows) == 0 {
		return
	}
	width := 0
	for _, r := range rows {
		if len(r[0]) > width {
			width = len(r[0])
		}
	}
	for _, r := range rows {
		fmt.Fprintf(os.Stdout, "  %s %s\n", Bold(pad(r[0], width)), r[1])
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
