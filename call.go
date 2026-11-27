package main

// Voice calls are handed off to lowcord-call.exe: a bare WebView2 window
// (Chromium engine built into Windows) with no browser around it. It only
// runs during a call. Native voice would need DAVE (MLS E2EE), Opus and
// audio I/O compiled into lowcord itself.
//
// Fallback (no lowcord-call.exe, or not Windows): a Chromium --app window
// with a dedicated, stripped profile.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func callHelper() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), "lowcord-call.exe")
	if _, err := os.Stat(p); err != nil || runtime.GOOS != "windows" {
		return ""
	}
	return p
}

func browserPath() string {
	if p := os.Getenv("LOWCORD_BROWSER"); p != "" {
		return p
	}
	var cands []string
	if runtime.GOOS == "windows" {
		for _, base := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles"), os.Getenv("LOCALAPPDATA")} {
			if base == "" {
				continue
			}
			cands = append(cands,
				filepath.Join(base, `Microsoft\Edge\Application\msedge.exe`),
				filepath.Join(base, `Google\Chrome\Application\chrome.exe`),
				filepath.Join(base, `BraveSoftware\Brave-Browser\Application\brave.exe`))
		}
	} else {
		for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "microsoft-edge", "brave-browser"} {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
		cands = append(cands, "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge")
	}
	for _, p := range cands {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// openCallWindow returns whether the bare WebView2 helper was used (it logs
// in and clicks for you) or the browser fallback (log in once, click yourself).
func openCallWindow(mode, url, token string) (helper bool, err error) {
	var cmd *exec.Cmd
	if h := callHelper(); h != "" {
		cmd = exec.Command(h, mode, url)
		cmd.Env = append(os.Environ(), "LOWCORD_CALL_TOKEN="+token)
		helper = true
	} else {
		b := browserPath()
		if b == "" {
			return false, errors.New("no lowcord-call.exe and no Chromium-based browser found (set LOWCORD_BROWSER)")
		}
		cfg, _ := os.UserConfigDir()
		cmd = exec.Command(b, "--app="+url,
			"--user-data-dir="+filepath.Join(cfg, "lowcord", "voice-profile"),
			"--window-size=420,640", "--no-first-run", "--no-default-browser-check",
			"--disable-extensions", "--disable-sync", "--disable-gpu", "--renderer-process-limit=1",
			"--disable-background-networking", "--disable-component-update", "--disable-default-apps",
			"--disable-features=Translate,MediaRouter,OptimizationHints",
			"--js-flags=--optimize-for-size --no-opt --no-maglev --lazy-feedback-allocation --max-lazy --max-old-space-size=256")
	}
	if err := cmd.Start(); err != nil {
		return helper, err
	}
	return helper, cmd.Process.Release()
}
