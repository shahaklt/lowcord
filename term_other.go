//go:build !windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Non-Windows fallback: raw mode via stty, token in a 0600 file.

func termInit() func() {
	exec.Command("stty", "-F", "/dev/tty", "raw", "-echo").Run()
	return func() { exec.Command("stty", "-F", "/dev/tty", "sane").Run() }
}

func readKeys(ch chan<- rune) { readKeysPlain(ch) }

var cachedWidth int

func termWidth() int {
	if cachedWidth == 0 {
		cachedWidth = queryWidth()
	}
	return cachedWidth
}

func queryWidth() int {
	out, err := exec.Command("stty", "-F", "/dev/tty", "size").Output()
	if err == nil {
		f := strings.Fields(string(out))
		if len(f) == 2 {
			n := 0
			for _, c := range f[1] {
				n = n*10 + int(c-'0')
			}
			if n > 0 {
				return n
			}
		}
	}
	return 80
}

func tokenPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "lowcord", "token")
}

func saveToken(t string) error {
	os.MkdirAll(filepath.Dir(tokenPath()), 0o700)
	return os.WriteFile(tokenPath(), []byte(t), 0o600)
}

func loadToken() string {
	b, _ := os.ReadFile(tokenPath())
	return strings.TrimSpace(string(b))
}

func deleteToken() { os.Remove(tokenPath()) }
