package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"
)

const api = "https://discord.com/api/v9"

// Look like the regular web client. Build number can be overridden with
// LOWCORD_BUILD if Discord starts gating on a newer one.
const userAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"

var superProps = map[string]any{
	"os":                  "Windows",
	"browser":             "Chrome",
	"device":              "",
	"system_locale":       "en-US",
	"browser_user_agent":  userAgent,
	"browser_version":     "142.0.0.0",
	"os_version":          "10",
	"referrer":            "",
	"referring_domain":    "",
	"release_channel":     "stable",
	"client_build_number": buildNumber(),
	"client_event_source": nil,
}

var superPropsHeader = func() string {
	b, _ := json.Marshal(superProps)
	return base64.StdEncoding.EncodeToString(b)
}()

func buildNumber() int {
	if n, err := strconv.Atoi(os.Getenv("LOWCORD_BUILD")); err == nil {
		return n
	}
	return 470000
}

var httpc = &http.Client{Timeout: 20 * time.Second}

func request(token, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	for attempt := 0; attempt < 3; attempt++ {
		if rd != nil {
			rd.(*bytes.Reader).Seek(0, io.SeekStart)
		}
		req, err := http.NewRequest(method, api+path, rd)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", token)
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("X-Super-Properties", superPropsHeader)
		req.Header.Set("X-Discord-Locale", "en-US")
		req.Header.Set("Accept", "*/*")
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := httpc.Do(req)
		if err != nil {
			return err
		}
		if resp.StatusCode == 429 {
			var rl struct {
				RetryAfter float64 `json:"retry_after"`
			}
			json.NewDecoder(resp.Body).Decode(&rl)
			resp.Body.Close()
			if rl.RetryAfter > 10 {
				return fmt.Errorf("rate limited for %.0fs", rl.RetryAfter)
			}
			time.Sleep(time.Duration(rl.RetryAfter*1000+100) * time.Millisecond)
			continue
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			var e struct {
				Message string `json:"message"`
			}
			json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
			if e.Message == "" {
				e.Message = resp.Status
			}
			return fmt.Errorf("%s", e.Message)
		}
		if out != nil {
			return json.NewDecoder(resp.Body).Decode(out)
		}
		io.Copy(io.Discard, resp.Body)
		return nil
	}
	return fmt.Errorf("rate limited")
}

// nonce: a snowflake for "now", like the official client sends.
func nonce() string {
	return strconv.FormatUint(uint64(time.Now().UnixMilli()-1420070400000)<<22, 10)
}
