package main

import (
	"fmt"
	"hash/fnv"
	"strings"
)

// Truecolor ANSI styling. Everything is plain strings built once per line:
// no screen buffer, no redraw loop. NO_COLOR=1 turns it all off.

var noColor bool

type rgb struct{ r, g, b uint8 }

var (
	accentA  = rgb{168, 85, 247} // violet
	accentB  = rgb{34, 211, 238} // cyan
	cMuted   = rgb{107, 114, 128}
	cSoft    = rgb{156, 163, 175}
	cText    = rgb{229, 231, 235}
	cPink    = rgb{244, 114, 182}
	cYellow  = rgb{250, 204, 21}
	cGreen   = rgb{74, 222, 128}
	cRed     = rgb{248, 113, 113}
	userPals = []rgb{
		{248, 113, 113}, {251, 146, 60}, {250, 204, 21}, {163, 230, 53},
		{74, 222, 128}, {45, 212, 191}, {56, 189, 248}, {129, 140, 248},
		{192, 132, 252}, {244, 114, 182}, {251, 113, 133}, {125, 211, 252},
	}
)

const rst = "\x1b[0m"

func fg(c rgb) string {
	if noColor {
		return ""
	}
	return fmt.Sprintf("\x1b[38;2;%d;%d;%dm", c.r, c.g, c.b)
}

func paint(c rgb, s string) string {
	if noColor {
		return s
	}
	return fg(c) + s + rst
}

func bold(s string) string {
	if noColor {
		return s
	}
	return "\x1b[1m" + s + "\x1b[22m"
}

func mix(a, b rgb, t float64) rgb {
	l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t) }
	return rgb{l(a.r, b.r), l(a.g, b.g), l(a.b, b.b)}
}

// gradient colours each rune along a violet→cyan sweep.
func gradient(s string) string {
	if noColor {
		return s
	}
	rs := []rune(s)
	var b strings.Builder
	for i, r := range rs {
		t := 0.0
		if len(rs) > 1 {
			t = float64(i) / float64(len(rs)-1)
		}
		if r == ' ' {
			b.WriteRune(r)
			continue
		}
		b.WriteString(fg(mix(accentA, accentB, t)))
		b.WriteRune(r)
	}
	b.WriteString(rst)
	return b.String()
}

func userColor(id string) rgb {
	h := fnv.New32a()
	h.Write([]byte(id))
	return userPals[h.Sum32()%uint32(len(userPals))]
}

// ---- banner: standard figlet glyphs, joined at runtime so it always lines up ----

var glyphs = map[rune][5]string{
	'l': {" _ ", "| |", "| |", "| |", "|_|"},
	'o': {"       ", "  ___  ", " / _ \\ ", "| (_) |", " \\___/ "},
	'w': {"          ", "__      __", "\\ \\ /\\ / /", " \\ V  V / ", "  \\_/\\_/  "},
	'c': {"      ", "  ___ ", " / __|", "| (__ ", " \\___|"},
	'r': {"      ", " _ __ ", "| '__|", "| |   ", "|_|   "},
	'd': {"     _ ", "  __| |", " / _` |", "| (_| |", " \\__,_|"},
}

func banner() string {
	var rows [5]string
	for _, ch := range "lowcord" {
		for i := range rows {
			rows[i] += glyphs[ch][i]
		}
	}
	var b strings.Builder
	b.WriteString("\n")
	for _, r := range rows {
		b.WriteString("  " + gradient(r) + "\n")
	}
	b.WriteString("  " + paint(cMuted, "─── text-only discord · ~8 MB RAM · ") +
		paint(cSoft, "/help") + paint(cMuted, " ───") + "\n")
	return b.String()
}

// ---- reusable bits ----

func info(s string) string  { return paint(cMuted, " · "+s) }
func warn(s string) string  { return paint(cRed, " ✖ "+s) }
func okMsg(s string) string { return paint(cGreen, " ✔ ") + paint(cSoft, s) }

func header(title string) string {
	line := strings.Repeat("─", 34)
	return paint(accentA, "╭"+line) + "\n" +
		paint(accentA, "│ ") + title + "\n" +
		paint(accentA, "╰"+line)
}

func num(i int) string { return paint(accentB, fmt.Sprintf("%4d", i)) + paint(cMuted, " │ ") }

func section(name string) string {
	return paint(cMuted, "     ┄┄ ") + paint(cPink, strings.ToUpper(name)) + paint(cMuted, " ┄┄")
}
