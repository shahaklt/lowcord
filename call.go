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
	"strconv"
	"strings"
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

// Preferred microphone for calls: a case-insensitive substring of the
// device name (e.g. "c920"). Empty means the Windows default.
func micPath() string {
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "lowcord", "mic.txt")
}

func loadMic() string {
	b, _ := os.ReadFile(micPath())
	return strings.TrimSpace(string(b))
}

func saveMic(name string) error {
	if name == "" {
		err := os.Remove(micPath())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	os.MkdirAll(filepath.Dir(micPath()), 0o700)
	return os.WriteFile(micPath(), []byte(name), 0o600)
}

// micTest opens the call mic inside the real call engine for 4 seconds and
// returns the device it got and the peak level heard (0..1).
func micTest() (device string, peak float64, err error) {
	h := callHelper()
	if h == "" {
		return "", 0, errors.New("lowcord-call.exe not found next to lowcord.exe")
	}
	cmd := exec.Command(h, "mictest", "https://discord.com/robots.txt")
	cmd.Env = append(os.Environ(), "LOWCORD_CALL_MIC="+loadMic())
	out, err := cmd.Output()
	if err != nil && len(out) == 0 {
		return "", 0, err
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 3)
	if len(parts) != 3 {
		return "", 0, errors.New("no result from the call engine")
	}
	if parts[0] != "OK" {
		return "", 0, errors.New(parts[1])
	}
	peak, _ = strconv.ParseFloat(parts[2], 64)
	return parts[1], peak, nil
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
		cmd.Env = append(os.Environ(), "LOWCORD_CALL_TOKEN="+token, "LOWCORD_CALL_MIC="+loadMic())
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
