package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	crypt32          = syscall.NewLazyDLL("crypt32.dll")
	pGetConsoleMode  = kernel32.NewProc("GetConsoleMode")
	pSetConsoleMode  = kernel32.NewProc("SetConsoleMode")
	pReadConsoleW    = kernel32.NewProc("ReadConsoleW")
	pGetScreenBuf    = kernel32.NewProc("GetConsoleScreenBufferInfo")
	pSetConsoleTitle = kernel32.NewProc("SetConsoleTitleW")
	pLocalFree       = kernel32.NewProc("LocalFree")
	pProtect         = crypt32.NewProc("CryptProtectData")
	pUnprotect       = crypt32.NewProc("CryptUnprotectData")
)

func consoleMode(h uintptr) (uint32, bool) {
	var m uint32
	r, _, _ := pGetConsoleMode.Call(h, uintptr(unsafe.Pointer(&m)))
	return m, r != 0
}

// termInit: raw keyboard input (no echo/line buffering, Ctrl+C as a key)
// and ANSI escape processing on output. Returns a restore func.
func termInit() func() {
	in, out := os.Stdin.Fd(), os.Stdout.Fd()
	inMode, ok1 := consoleMode(in)
	outMode, ok2 := consoleMode(out)
	if ok1 {
		pSetConsoleMode.Call(in, uintptr(inMode&^(0x1|0x2|0x4))) // -PROCESSED -LINE -ECHO
	}
	if ok2 {
		pSetConsoleMode.Call(out, uintptr(outMode|0x1|0x4)) // +PROCESSED +VT
	}
	t, _ := syscall.UTF16PtrFromString("lowcord")
	pSetConsoleTitle.Call(uintptr(unsafe.Pointer(t)))
	return func() {
		if ok1 {
			pSetConsoleMode.Call(in, uintptr(inMode))
		}
		if ok2 {
			pSetConsoleMode.Call(out, uintptr(outMode))
		}
	}
}

func readKeys(ch chan<- rune) {
	h := os.Stdin.Fd()
	if _, ok := consoleMode(h); !ok { // not a console: plain byte stream
		readKeysPlain(ch)
		return
	}
	var buf [256]uint16
	for {
		var n uint32
		r, _, _ := pReadConsoleW.Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), 0)
		if r == 0 {
			close(ch)
			return
		}
		for _, c := range utf16.Decode(buf[:n]) {
			ch <- c
		}
	}
}

func termWidth() int {
	var info struct {
		size, cursor        [2]int16
		attr                uint16
		left, top, right, b int16
		max                 [2]int16
	}
	r, _, _ := pGetScreenBuf.Call(os.Stdout.Fd(), uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		return 80
	}
	return int(info.right-info.left) + 1
}

// ---- token storage: encrypted with Windows DPAPI (bound to your user account) ----

type blob struct {
	n uint32
	p *byte
}

func tokenPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "lowcord", "token.bin")
}

func dpapi(proc *syscall.LazyProc, data []byte) ([]byte, bool) {
	if len(data) == 0 {
		return nil, false
	}
	in := blob{uint32(len(data)), &data[0]}
	var out blob
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(&in)), 0, 0, 0, 0, 1, uintptr(unsafe.Pointer(&out)))
	if r == 0 {
		return nil, false
	}
	defer pLocalFree.Call(uintptr(unsafe.Pointer(out.p)))
	return append([]byte(nil), unsafe.Slice(out.p, out.n)...), true
}

func saveToken(t string) error {
	enc, ok := dpapi(pProtect, []byte(t))
	if !ok {
		return syscall.EINVAL
	}
	p := tokenPath()
	os.MkdirAll(filepath.Dir(p), 0o700)
	return os.WriteFile(p, enc, 0o600)
}

func loadToken() string {
	b, err := os.ReadFile(tokenPath())
	if err != nil {
		return ""
	}
	dec, _ := dpapi(pUnprotect, b)
	return string(dec)
}

func deleteToken() { os.Remove(tokenPath()) }
