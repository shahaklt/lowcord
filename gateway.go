package main

// Minimal Discord gateway client: hand-rolled WebSocket (RFC 6455) over TLS,
// zlib-stream transport compression streamed straight into a JSON decoder.
// No third-party dependencies.

import (
	"bufio"
	"compress/zlib"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"sync/atomic"
	"time"
)

const gatewayURL = "wss://gateway.discord.gg/?v=9&encoding=json&compress=zlib-stream"

// ---------- WebSocket ----------

type wsConn struct {
	c  net.Conn
	br *bufio.Reader
	mu sync.Mutex // guards writes
}

type closeErr struct{ code int }

func (e closeErr) Error() string { return fmt.Sprintf("gateway closed (%d)", e.code) }

func wsDial(raw string) (*wsConn, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	host := u.Host
	if u.Port() == "" {
		host += ":443"
	}
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 15 * time.Second}, "tcp", host,
		&tls.Config{ServerName: u.Hostname(), NextProtos: []string{"http/1.1"}})
	if err != nil {
		return nil, err
	}
	var k [16]byte
	rand.Read(k[:])
	req := "GET " + u.RequestURI() + " HTTP/1.1\r\nHost: " + u.Host +
		"\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: " +
		base64.StdEncoding.EncodeToString(k[:]) + "\r\nUser-Agent: " + userAgent +
		"\r\nOrigin: https://discord.com\r\n\r\n"
	c.SetDeadline(time.Now().Add(15 * time.Second))
	if _, err := io.WriteString(c, req); err != nil {
		c.Close()
		return nil, err
	}
	br := bufio.NewReaderSize(c, 16<<10)
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		c.Close()
		return nil, err
	}
	if resp.StatusCode != 101 {
		c.Close()
		return nil, fmt.Errorf("websocket upgrade failed: %s", resp.Status)
	}
	c.SetDeadline(time.Time{})
	return &wsConn{c: c, br: br}, nil
}

func (w *wsConn) write(op byte, p []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	h := make([]byte, 0, 14+len(p))
	h = append(h, 0x80|op)
	switch n := len(p); {
	case n < 126:
		h = append(h, 0x80|byte(n))
	case n < 65536:
		h = append(h, 0x80|126, byte(n>>8), byte(n))
	default:
		h = append(h, 0x80|127)
		h = binary.BigEndian.AppendUint64(h, uint64(n))
	}
	var m [4]byte
	rand.Read(m[:])
	h = append(h, m[:]...)
	for i, b := range p {
		h = append(h, b^m[i&3])
	}
	w.c.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := w.c.Write(h)
	return err
}

func (w *wsConn) close(code int) {
	w.write(0x8, []byte{byte(code >> 8), byte(code)})
	w.c.Close()
}

// pump copies data-frame payloads into dst (no per-message buffering) and
// answers control frames. Returns when the connection ends.
func (w *wsConn) pump(dst io.Writer) error {
	var hdr [8]byte
	for {
		if _, err := io.ReadFull(w.br, hdr[:2]); err != nil {
			return err
		}
		op := hdr[0] & 0xf
		masked := hdr[1]&0x80 != 0
		n := uint64(hdr[1] & 0x7f)
		switch n {
		case 126:
			if _, err := io.ReadFull(w.br, hdr[:2]); err != nil {
				return err
			}
			n = uint64(binary.BigEndian.Uint16(hdr[:2]))
		case 127:
			if _, err := io.ReadFull(w.br, hdr[:8]); err != nil {
				return err
			}
			n = binary.BigEndian.Uint64(hdr[:8])
		}
		var mask [4]byte
		if masked {
			if _, err := io.ReadFull(w.br, mask[:]); err != nil {
				return err
			}
		}
		if op < 0x8 { // text/binary/continuation: stream to decoder
			if _, err := io.CopyN(dst, w.br, int64(n)); err != nil {
				return err
			}
			continue
		}
		if n > 125 {
			return errors.New("bad control frame")
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(w.br, p); err != nil {
			return err
		}
		switch op {
		case 0x8:
			code := 1005
			if len(p) >= 2 {
				code = int(binary.BigEndian.Uint16(p))
			}
			w.c.Close()
			return closeErr{code}
		case 0x9:
			w.write(0xA, p)
		}
	}
}

// ---------- Gateway ----------

type payload struct {
	Op int             `json:"op"`
	D  json.RawMessage `json:"d"`
	S  *int64          `json:"s"`
	T  string          `json:"t"`
}

type event struct {
	t     string
	d     json.RawMessage
	ready *Ready
	info  string // status text for the UI
	fatal bool
}

type Gateway struct {
	token     string
	events    chan event
	seq       atomic.Int64
	sessionID string
	resumeURL string
	quitting  atomic.Bool
	mu        sync.Mutex
	ws        *wsConn
}

type invalidSession struct{ resumable bool }

func (e invalidSession) Error() string { return "invalid session" }

var errReconnect = errors.New("reconnect requested")

func (g *Gateway) send(op int, d any) error {
	b, err := json.Marshal(map[string]any{"op": op, "d": d})
	if err != nil {
		return err
	}
	g.mu.Lock()
	ws := g.ws
	g.mu.Unlock()
	if ws == nil {
		return errors.New("not connected")
	}
	return ws.write(0x1, b)
}

func (g *Gateway) Close() {
	g.quitting.Store(true)
	g.mu.Lock()
	if g.ws != nil {
		g.ws.close(1000) // 1000 = end session (you go offline immediately)
	}
	g.mu.Unlock()
}

func (g *Gateway) Run() {
	backoff := time.Second
	for !g.quitting.Load() {
		u := gatewayURL
		if g.sessionID != "" && g.resumeURL != "" {
			u = g.resumeURL + "/?v=9&encoding=json&compress=zlib-stream"
		}
		ok, err := g.connect(u)
		if g.quitting.Load() {
			return
		}
		var ce closeErr
		var is invalidSession
		switch {
		case errors.As(err, &ce):
			switch ce.code {
			case 4004:
				g.events <- event{info: "authentication failed: token is invalid", fatal: true}
				return
			case 4010, 4011, 4012, 4013, 4014:
				g.events <- event{info: err.Error(), fatal: true}
				return
			case 4007, 4009, 1000, 1001:
				g.sessionID = ""
			}
		case errors.As(err, &is):
			if !is.resumable {
				g.sessionID = ""
			}
			time.Sleep(time.Duration(1000+randInt(4000)) * time.Millisecond)
		}
		if ok {
			backoff = time.Second
		}
		g.events <- event{info: fmt.Sprintf("disconnected (%v), reconnecting in %s", err, backoff)}
		time.Sleep(backoff)
		if backoff < 30*time.Second {
			backoff *= 2
		}
	}
}

// connect runs one connection to completion. ok reports whether the
// session reached READY/RESUMED (used to reset backoff).
func (g *Gateway) connect(u string) (ok bool, err error) {
	ws, err := wsDial(u)
	if err != nil {
		return false, err
	}
	g.mu.Lock()
	g.ws = ws
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.ws = nil
		g.mu.Unlock()
		ws.c.Close()
	}()

	pr, pw := io.Pipe()
	go func() { pw.CloseWithError(ws.pump(pw)) }()
	defer pr.Close()
	zr, err := zlib.NewReader(pr)
	if err != nil {
		return false, err
	}
	dec := json.NewDecoder(zr)

	var hello payload
	if err := dec.Decode(&hello); err != nil {
		return false, err
	}
	if hello.Op != 10 {
		return false, errors.New("expected hello")
	}
	var h struct {
		Interval int `json:"heartbeat_interval"`
	}
	json.Unmarshal(hello.D, &h)

	var acked atomic.Bool
	acked.Store(true)
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		iv := time.Duration(h.Interval) * time.Millisecond
		t := time.NewTimer(time.Duration(randInt(h.Interval)) * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			if !acked.Swap(false) { // zombie connection
				ws.c.Close()
				return
			}
			g.sendHeartbeat()
			t.Reset(iv)
		}
	}()

	if g.sessionID != "" {
		err = g.send(6, map[string]any{"token": g.token, "session_id": g.sessionID, "seq": g.seq.Load()})
	} else {
		g.seq.Store(0)
		err = g.send(2, identifyPayload(g.token))
	}
	if err != nil {
		return false, err
	}

	for {
		var p payload
		if err := dec.Decode(&p); err != nil {
			return ok, err
		}
		if p.S != nil {
			g.seq.Store(*p.S)
		}
		switch p.Op {
		case 0:
			switch p.T {
			case "READY":
				r := new(Ready)
				if err := json.Unmarshal(p.D, r); err != nil {
					return ok, fmt.Errorf("parse READY: %w", err)
				}
				g.sessionID, g.resumeURL = r.SessionID, r.ResumeGatewayURL
				ok = true
				g.events <- event{t: p.T, ready: r}
			case "RESUMED":
				ok = true
				g.events <- event{info: "resumed"}
			default:
				if wanted[p.T] {
					g.events <- event{t: p.T, d: p.D}
				}
			}
		case 1:
			g.sendHeartbeat()
		case 7:
			ws.close(4000)
			return ok, errReconnect
		case 9:
			var r bool
			json.Unmarshal(p.D, &r)
			return ok, invalidSession{r}
		case 11:
			acked.Store(true)
		}
	}
}

func (g *Gateway) sendHeartbeat() {
	s := g.seq.Load()
	if s == 0 {
		g.send(1, nil)
	} else {
		g.send(1, s)
	}
}

// Only these dispatches are forwarded to the UI; everything else is dropped
// right after decoding the envelope.
var wanted = map[string]bool{
	"MESSAGE_CREATE": true, "GUILD_CREATE": true, "GUILD_DELETE": true,
	"CHANNEL_CREATE": true, "CHANNEL_DELETE": true, "READY_SUPPLEMENTAL": false,
}

// Capability bits (docs.discord.food): only ones that shrink READY or
// cut event volume. CLIENT_STATE_V2 deliberately off so guild fields stay flat.
const capabilities = 1<<0 | // LAZY_USER_NOTES
	1<<1 | // NO_AFFINE_USER_IDS
	1<<4 | // DEDUPE_USER_OBJECTS
	1<<5 | // PRIORITIZED_READY_PAYLOAD (members/presences deferred, we ignore them)
	1<<9 | // USER_SETTINGS_PROTO (drop legacy settings blob)
	1<<13 // DEBOUNCE_MESSAGE_REACTIONS

func identifyPayload(token string) map[string]any {
	return map[string]any{
		"token":        token,
		"capabilities": capabilities,
		"properties":   superProps,
		"compress":     false,
		"presence":     map[string]any{"status": "unknown", "since": 0, "activities": []any{}, "afk": false},
		"client_state": map[string]any{"guild_versions": map[string]any{}},
	}
}

func randInt(n int) int {
	if n <= 0 {
		return 0
	}
	var b [4]byte
	rand.Read(b[:])
	return int(binary.LittleEndian.Uint32(b[:]) % uint32(n))
}
