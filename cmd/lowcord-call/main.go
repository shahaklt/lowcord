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
	"time"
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
  // Every permission is allowed at the WebView2 level (see main), so turn
  // desktop notifications off here: Discord's own popups aren't wanted.
  try {
    Notification.requestPermission = () => Promise.resolve('denied');
    Object.defineProperty(Notification, 'permission', { get: () => 'denied' });
  } catch (e) {}

  // Use the mic chosen with lowcord's /mic (name substring) whenever Discord
  // asks for the system default.
  const MIC = %MIC%;
  if (MIC && navigator.mediaDevices) {
    const md = navigator.mediaDevices, gum = md.getUserMedia.bind(md);
    const find = async () => {
      let ds = await md.enumerateDevices();
      if (!ds.some(d => d.label)) { (await gum({ audio: true })).getTracks().forEach(t => t.stop()); ds = await md.enumerateDevices(); }
      return ds.find(d => d.kind === 'audioinput' && d.deviceId !== 'default' && d.deviceId !== 'communications' &&
                          d.label.toLowerCase().includes(MIC.toLowerCase()));
    };
    md.getUserMedia = async (c) => {
      if (c && c.audio) {
        const a = typeof c.audio === 'object' ? c.audio : {};
        let cur = a.deviceId;
        if (cur && typeof cur === 'object') cur = cur.exact || cur.ideal;
        if (Array.isArray(cur)) cur = cur[0];
        if (!cur || cur === 'default' || cur === 'communications') {
          const d = await find();
          if (d) c = Object.assign({}, c, { audio: Object.assign({}, a, { deviceId: { exact: d.deviceId } }) });
        }
      }
      return gum(c);
    };
  }

  const mode = %MODE%;
  if (mode === 'mictest') {
    (async () => {
      try {
        const s = await navigator.mediaDevices.getUserMedia({ audio: true });
        const tr = s.getAudioTracks()[0];
        const ctx = new AudioContext(), an = ctx.createAnalyser();
        ctx.createMediaStreamSource(s).connect(an);
        const buf = new Float32Array(an.fftSize);
        let peak = 0;
        const t0 = Date.now();
        while (Date.now() - t0 < 4000) {
          await new Promise(r => setTimeout(r, 50));
          an.getFloatTimeDomainData(buf);
          for (const v of buf) peak = Math.max(peak, Math.abs(v));
        }
        tr.stop();
        window.lowcordReport('OK|' + tr.label + '|' + peak.toFixed(4));
      } catch (e) { window.lowcordReport('ERR|' + e.name + ': ' + e.message + '|0'); }
      window.lowcordHangup();
    })();
    return;
  }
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

	// The high-level wrapper doesn't expose permissions, so reach the Chromium
	// instance it holds. Its per-kind lookup is broken upstream (it passes the
	// kind *value* where WebView2 wants a pointer, so every request reads as
	// "unknown"), which left the mic stuck behind a prompt. Allow globally
	// instead: this window only ever loads discord.com, and notifications are
	// switched off in the page script.
	if f := reflect.ValueOf(w).Elem().FieldByName("browser"); f.IsValid() {
		if c, ok := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface().(*edge.Chromium); ok {
			c.SetGlobalPermission(edge.CoreWebView2PermissionStateAllow)
		}
	}

	w.Bind("lowcordHangup", func() { w.Terminate() })
	w.Bind("lowcordReport", func(s string) { os.Stdout.WriteString(s + "\n") })
	if mode == "mictest" {
		go func() { time.Sleep(25 * time.Second); w.Dispatch(w.Terminate) }()
	}
	tok, _ := json.Marshal(token)
	md, _ := json.Marshal(mode)
	mic, _ := json.Marshal(os.Getenv("LOWCORD_CALL_MIC"))
	w.Init(strings.NewReplacer("%TOKEN%", string(tok), "%MODE%", string(md), "%MIC%", string(mic)).Replace(script))
	w.Navigate(url)
	w.Run()
}
