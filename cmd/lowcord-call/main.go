//go:build windows

// lowcord-call: the smallest possible host for a Discord voice call.
//
// It is a bare Win32 window with a WebView2 control inside (the Chromium
// engine that ships with Windows 11), with no browser UI, tabs, extensions,
// sync, history, autofill, devtools or context menu. It loads one Discord
// page, grants microphone access to discord.com, logs in with lowcord's
// token, presses the call/join button and exits when the call ends.
//
// Usage (launched by lowcord, token passed via environment, never argv):
//
//	LOWCORD_CALL_TOKEN=... lowcord-call.exe <call|answer|join> <discord url>
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/pkg/edge"
)

// Chromium switches: one renderer, software compositing (it's a voice
// window), and every background service turned off.
var browserArgs = strings.Join([]string{
	"--disable-gpu",
	"--renderer-process-limit=1",
	"--disable-background-networking",
	"--disable-component-update",
	"--disable-default-apps",
	"--disable-domain-reliability",
	"--disable-breakpad",
	"--disable-sync",
	"--disable-extensions",
	"--no-pings",
	"--disable-features=Translate,MediaRouter,OptimizationHints,AutofillServerCommunication,SpareRendererForSitePerProcess,msSmartScreenProtection,msEdgeShopping,msWebOOUI",
	// Measured: ~450 MB -> ~325 MB total. Leaves WebAssembly on, which
	// Discord's DAVE call encryption needs (--lite-mode removes it).
	`--js-flags="--optimize-for-size --no-opt --no-maglev --lazy-feedback-allocation --max-lazy --max-old-space-size=256"`,
}, " ")

const script = `(() => {
  if (window.top !== window || location.hostname !== 'discord.com') return;
  const T = %TOKEN%;
  if (T) try { localStorage.setItem('token', JSON.stringify(T)); } catch (e) {}
  const mode = %MODE%;
  const q = s => document.querySelector(s);
  const btn = re => [...document.querySelectorAll('button,[role=button]')]
    .find(b => re.test((b.getAttribute('aria-label') || b.textContent || '').trim()));
  let clicked = false, inCall = false, t0 = Date.now();
  const iv = setInterval(() => {
    if (q('[aria-label="Disconnect"]')) inCall = true;
    else if (inCall) { clearInterval(iv); window.lowcordHangup && window.lowcordHangup(); return; }
    if (clicked || Date.now() - t0 > 45000) return;
    const b = mode === 'call'   ? btn(/^Start Voice Call$/i)
            : mode === 'answer' ? btn(/^Join Call$/i)
            : mode === 'join'   ? btn(/^Join Voice$/i) : null;
    if (b) { b.click(); clicked = true; }
  }, 1000);
})();`

func main() {
	if len(os.Args) < 3 || !strings.HasPrefix(os.Args[2], "https://discord.com/") {
		os.Exit(2)
	}
	mode, url := os.Args[1], os.Args[2]
	token := os.Getenv("LOWCORD_CALL_TOKEN")
	os.Unsetenv("LOWCORD_CALL_TOKEN") // don't leak into the browser processes' env

	args := browserArgs
	if extra := os.Getenv("LOWCORD_CALL_ARGS"); extra != "" {
		args += " " + extra
	}
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", args)
	cfg, _ := os.UserConfigDir()

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  filepath.Join(cfg, "lowcord", "webview"),
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title: "lowcord call", Width: 420, Height: 640, Center: true,
		},
	})
	if w == nil {
		os.Stderr.WriteString("WebView2 runtime not available\n")
		os.Exit(1)
	}
	defer w.Destroy()

	// The high-level wrapper doesn't expose permissions; reach the Chromium
	// instance it holds and pre-grant the mic so no prompt appears.
	if f := reflect.ValueOf(w).Elem().FieldByName("browser"); f.IsValid() {
		if c, ok := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface().(*edge.Chromium); ok {
			c.SetPermission(edge.CoreWebView2PermissionKindMicrophone, edge.CoreWebView2PermissionStateAllow)
			c.SetPermission(edge.CoreWebView2PermissionKindNotifications, edge.CoreWebView2PermissionStateDeny)
		}
	}

	w.Bind("lowcordHangup", func() { w.Terminate() })
	tok, _ := json.Marshal(token)
	md, _ := json.Marshal(mode)
	w.Init(strings.NewReplacer("%TOKEN%", string(tok), "%MODE%", string(md)).Replace(script))
	w.Navigate(url)
	w.Run()
}
