// lowcord: a minimal, line-based Discord client. Text only, no TUI frame,
// no images, no animations. One static binary, no dependencies.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"runtime"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type gInfo struct {
	id, name string
	chans    []*Channel // visible text channels, display order
	vchans   []*Channel // visible voice/stage channels
	headers  map[string]string
	roles    map[string]string // role id -> name
}

type client struct {
	gw      *Gateway
	token   string
	ui      chan func()
	me      User
	guilds  []*gInfo
	gByID   map[string]*gInfo
	chans   map[string]*Channel
	users   map[string]User
	dmSnap  []*Channel
	curG    *gInfo
	cur     *Channel
	oldest  string
	lastMsg string
	notify  *Channel
	ringing *Channel // last incoming call
	ackID   string
	ackTmr  *time.Timer
	input   []rune
	started bool
}

func main() {
	runtime.GOMAXPROCS(2)
	debug.SetGCPercent(50)
	noColor = os.Getenv("NO_COLOR") != ""
	restore := termInit()
	keys := make(chan rune, 256)
	go readKeys(keys)

	c := &client{ui: make(chan func(), 64), chans: map[string]*Channel{}, users: map[string]User{}, gByID: map[string]*gInfo{}}
	exit := func(code int) {
		if c.gw != nil {
			c.gw.Close()
		}
		restore()
		os.Stdout.WriteString("\r\n")
		os.Exit(code)
	}

	c.token = strings.TrimSpace(os.Getenv("DISCORD_TOKEN"))
	if c.token == "" {
		c.token = loadToken()
	}
	if c.token == "" {
		c.token = promptToken(keys)
		if c.token == "" {
			exit(1)
		}
		if err := saveToken(c.token); err != nil {
			c.print(warn("could not save token: " + err.Error()))
		}
	}

	c.gw = &Gateway{token: c.token, events: make(chan event, 256)}
	go c.gw.Run()
	os.Stdout.WriteString(strings.ReplaceAll(banner(), "\n", "\r\n"))
	c.print(info("connecting..."))

	for {
		select {
		case r, ok := <-keys:
			if !ok {
				exit(0)
			}
			if c.key(r) {
				exit(0)
			}
		case ev := <-c.gw.events:
			if ev.fatal {
				c.print(warn(ev.info))
				if strings.Contains(ev.info, "token") {
					deleteToken()
					c.print(info("saved token removed; run lowcord again to enter a new one"))
				}
				exit(1)
			}
			c.event(ev)
		case f := <-c.ui:
			f()
		}
	}
}

func promptToken(keys chan rune) string {
	os.Stdout.WriteString("lowcord: no token saved.\r\n" +
		"Get it from discord.com in a browser: F12 > Network > any /api request > 'Authorization' header.\r\n" +
		"It is stored encrypted (Windows DPAPI). Paste token (hidden), Enter: ")
	var t []rune
	for r := range keys {
		switch r {
		case '\r', '\n':
			os.Stdout.WriteString("\r\n")
			return strings.Trim(strings.TrimSpace(string(t)), `"`)
		case 3:
			return ""
		case 8, 127:
			if len(t) > 0 {
				t = t[:len(t)-1]
			}
		default:
			if r >= 32 {
				t = append(t, r)
			}
		}
	}
	return ""
}

// ---------- output ----------

func (c *client) prompt() string {
	switch {
	case c.cur == nil:
		return "lowcord ❯ "
	case c.cur.GuildID == "":
		return "@" + c.dmName(c.cur) + " ❯ "
	default:
		return "#" + c.cur.Name + " ❯ "
	}
}

func (c *client) styledPrompt() string {
	switch {
	case c.cur == nil:
		return gradient("lowcord") + paint(cMuted, " ❯ ")
	case c.cur.GuildID == "":
		return paint(cPink, "@"+c.dmName(c.cur)) + paint(cMuted, " ❯ ")
	default:
		return paint(accentB, "#"+c.cur.Name) + paint(cMuted, " ❯ ")
	}
}

// pad indents continuation lines under the message text column.
const pad = "        "

// highlight makes pings aimed at you stand out.
func (c *client) highlight(s string) string {
	if noColor || !strings.Contains(s, "@") {
		return s
	}
	for _, t := range []string{"@" + c.me.Name(), "@everyone", "@here"} {
		if t != "@" {
			s = strings.ReplaceAll(s, t, "\x1b[1m"+fg(cYellow)+t+rst)
		}
	}
	return s
}

func (c *client) redraw() {
	p := c.prompt()
	avail := termWidth() - utf8.RuneCountInString(p) - 1
	in := c.input
	if avail > 1 && len(in) > avail {
		in = append([]rune{'<'}, in[len(in)-avail+1:]...)
	}
	os.Stdout.WriteString("\r\x1b[2K" + c.styledPrompt() + string(in))
}

func (c *client) print(s string) {
	s = strings.ReplaceAll(s, "\n", "\r\n")
	os.Stdout.WriteString("\r\x1b[2K" + s + "\r\n")
	c.redraw()
}

// ---------- input ----------

func (c *client) key(r rune) (quit bool) {
	switch {
	case r == '\r' || r == '\n':
		line := string(c.input)
		c.input = c.input[:0]
		c.redraw()
		return c.line(line)
	case r == 3: // Ctrl+C
		return true
	case r == 8 || r == 127:
		if len(c.input) > 0 {
			c.input = c.input[:len(c.input)-1]
		}
	case r == 21 || r == 27: // Ctrl+U, Esc
		c.input = c.input[:0]
	case r == 23: // Ctrl+W
		s := strings.TrimRight(string(c.input), " ")
		if i := strings.LastIndex(s, " "); i >= 0 {
			c.input = []rune(s[:i+1])
		} else {
			c.input = c.input[:0]
		}
	case r == '\t':
		c.input = append(c.input, ' ')
	case r >= 32:
		c.input = append(c.input, r)
	default:
		return false
	}
	c.redraw()
	return false
}

func helpText() string {
	row := func(cmd, desc string) string {
		return "  " + paint(accentB, fmt.Sprintf("%-14s", cmd)) + paint(cSoft, desc) + "\n"
	}
	return header(gradient("commands")) + "\n" +
		section("navigate") + "\n" +
		row("/g", "list servers") +
		row("/g <n|name>", "pick a server and list its channels") +
		row("/c <n|name>", "open a channel (/c alone re-lists)") +
		row("/d [n|name]", "list DMs by recent activity / open one") +
		row("/j", "jump to the last mention or DM") +
		section("chat") + "\n" +
		row("<text>", "send to the open channel  (//x sends /x)") +
		row("/r <text>", "reply to the latest message") +
		row("/m", "load older messages") +
		section("voice") + "\n" +
		row("/call [n|name]", "call the open DM, or a DM by number/name") +
		row("/vc [n|name]", "list / join voice channels in this server") +
		row("/answer", "pick up the last incoming call") +
		row("/mic [name]", "pick the call mic by name, e.g. /mic c920") +
		row("/mictest", "check which mic calls use and that it hears you") +
		section("misc") + "\n" +
		row("/mem", "show memory use") +
		row("/clear", "clear the screen") +
		row("/logout", "forget saved token and quit") +
		row("/q", "quit  (Ctrl+C works too)") +
		paint(cMuted, "  keys: Backspace · Ctrl+W delete word · Ctrl+U / Esc clear line")
}

func (c *client) line(l string) bool {
	if strings.TrimSpace(l) == "" {
		return false
	}
	if !strings.HasPrefix(l, "/") || strings.HasPrefix(l, "//") {
		if strings.HasPrefix(l, "//") {
			l = l[1:]
		}
		c.send(l, "")
		return false
	}
	cmd, arg, _ := strings.Cut(l[1:], " ")
	arg = strings.TrimSpace(arg)
	if !c.started && cmd != "q" && cmd != "quit" && cmd != "logout" && cmd != "help" && cmd != "mem" && cmd != "mic" && cmd != "mictest" {
		c.print(info("still connecting..."))
		return false
	}
	switch cmd {
	case "q", "quit":
		return true
	case "help", "h", "?":
		c.print(helpText())
	case "clear":
		os.Stdout.WriteString("\x1b[2J\x1b[3J\x1b[H")
		c.redraw()
	case "mem":
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		c.print(fmt.Sprintf("heap in use %.1f MB, runtime total %.1f MB, goroutines %d, GCs %d",
			float64(ms.HeapInuse)/1e6, float64(ms.Sys-ms.HeapReleased)/1e6, runtime.NumGoroutine(), ms.NumGC))
	case "logout":
		deleteToken()
		return true
	case "g":
		if arg == "" {
			var b strings.Builder
			for i, g := range c.guilds {
				b.WriteString(num(i+1) + paint(cText, g.name) + "\n")
			}
			c.print(strings.TrimRight(b.String(), "\n"))
			return false
		}
		g := pick(c.guilds, arg, func(g *gInfo) string { return g.name })
		if g == nil {
			c.print(warn("no such server"))
			return false
		}
		c.curG = g
		c.listChannels()
	case "c":
		if c.curG == nil {
			c.print(warn("pick a server first: /g"))
			return false
		}
		if arg == "" {
			c.listChannels()
			return false
		}
		ch := pick(c.curG.chans, arg, func(ch *Channel) string { return ch.Name })
		if ch == nil {
			c.print(warn("no such channel"))
			return false
		}
		c.open(ch)
	case "d":
		if arg == "" || c.dmSnap == nil {
			c.dmSnap = c.sortedDMs()
		}
		if arg == "" {
			var b strings.Builder
			for i, ch := range c.dmSnap {
				if i == 40 {
					b.WriteString(info(fmt.Sprintf("... %d more (/d <name>)", len(c.dmSnap)-40)) + "\n")
					break
				}
				b.WriteString(num(i+1) + paint(cPink, "@ ") + paint(cText, c.dmName(ch)) + "\n")
			}
			c.print(strings.TrimRight(b.String(), "\n"))
			return false
		}
		ch := pick(c.dmSnap, arg, c.dmName)
		if ch == nil {
			c.print(warn("no such DM"))
			return false
		}
		c.open(ch)
	case "j":
		if c.notify == nil {
			c.print(info("no mentions or DMs yet"))
			return false
		}
		if g := c.gByID[c.notify.GuildID]; g != nil {
			c.curG = g
		}
		c.open(c.notify)
	case "m":
		if c.cur == nil || c.oldest == "" {
			c.print(info("nothing to load"))
			return false
		}
		c.history(c.cur, c.oldest)
	case "call":
		ch := c.cur
		if arg != "" {
			if c.dmSnap == nil {
				c.dmSnap = c.sortedDMs()
			}
			ch = pick(c.dmSnap, arg, c.dmName)
		}
		if ch == nil || ch.GuildID != "" {
			c.print(warn("open a DM first (/d), or /call <n|name>; for servers use /vc"))
			return false
		}
		c.startCall("call", "https://discord.com/channels/@me/"+ch.ID,
			paint(cPink, "@"+c.dmName(ch)), "click the phone icon at the top to ring them")
	case "vc":
		if c.curG == nil {
			c.print(warn("pick a server first: /g"))
			return false
		}
		if arg == "" {
			var b strings.Builder
			b.WriteString(header(gradient("✦ "+c.curG.name)+paint(cMuted, "  ›  voice")) + "\n")
			for i, ch := range c.curG.vchans {
				b.WriteString(num(i+1) + paint(cGreen, "🔊 ") + paint(cText, ch.Name) + "\n")
			}
			if len(c.curG.vchans) == 0 {
				b.WriteString(info("no voice channels you can see") + "\n")
			}
			c.print(strings.TrimRight(b.String(), "\n"))
			return false
		}
		ch := pick(c.curG.vchans, arg, func(ch *Channel) string { return ch.Name })
		if ch == nil {
			c.print(warn("no such voice channel"))
			return false
		}
		c.startCall("join", "https://discord.com/channels/"+ch.GuildID+"/"+ch.ID,
			paint(cGreen, "🔊 "+ch.Name), "click Join Voice if it doesn't connect")
	case "mic":
		if arg == "" {
			if m := loadMic(); m != "" {
				c.print(info("calls use the mic matching \"" + m + "\"  (/mic default to reset, /mic <name> to change)"))
			} else {
				c.print(info("calls use the Windows default mic  (/mic <name>, e.g. /mic c920)"))
			}
			return false
		}
		if strings.EqualFold(arg, "default") {
			arg = ""
		}
		if err := saveMic(arg); err != nil {
			c.print(warn("mic: " + err.Error()))
			return false
		}
		if arg == "" {
			c.print(okMsg("calls will use the Windows default mic"))
		} else {
			c.print(okMsg("calls will use the mic whose name contains \"" + arg + "\""))
		}
	case "mictest":
		c.print(paint(cGreen, " 🎙 ") + "testing your call mic: talk for 4 seconds...")
		go func() {
			dev, peak, err := micTest()
			c.ui <- func() {
				if err != nil {
					c.print(warn("mic test failed: " + err.Error()))
					return
				}
				bar := int(peak * 30)
				if bar > 30 {
					bar = 30
				}
				meter := paint(cGreen, strings.Repeat("█", bar)) + paint(cMuted, strings.Repeat("░", 30-bar))
				verdict := okMsg("hearing you")
				if peak < 0.02 {
					verdict = warn("almost silent: wrong mic, muted, or you didn't talk")
				}
				c.print(info("device: ") + bold(dev) + "\n " + meter + fmt.Sprintf(" %.2f  ", peak) + verdict)
			}
		}()
	case "answer":
		if c.ringing == nil {
			c.print(info("no incoming call"))
			return false
		}
		c.startCall("answer", "https://discord.com/channels/@me/"+c.ringing.ID,
			paint(cPink, "@"+c.dmName(c.ringing)), "click the green Join button")
	case "r":
		if c.cur == nil || c.lastMsg == "" || arg == "" {
			c.print(info("usage: /r <text>  (replies to the latest message)"))
			return false
		}
		c.send(arg, c.lastMsg)
	default:
		c.print(warn("unknown command, try /help"))
	}
	return false
}

// pick by 1-based index or case-insensitive name (exact, then prefix, then substring).
func pick[T any](xs []T, arg string, name func(T) string) (z T) {
	if n, err := strconv.Atoi(arg); err == nil {
		if n >= 1 && n <= len(xs) {
			return xs[n-1]
		}
		return z
	}
	a := strings.ToLower(strings.TrimLeft(arg, "#@"))
	for _, test := range []func(string) bool{
		func(s string) bool { return s == a },
		func(s string) bool { return strings.HasPrefix(s, a) },
		func(s string) bool { return strings.Contains(s, a) },
	} {
		for _, x := range xs {
			if test(strings.ToLower(name(x))) {
				return x
			}
		}
	}
	return z
}

func (c *client) listChannels() {
	var b strings.Builder
	b.WriteString(header(gradient("✦ "+c.curG.name)) + "\n")
	for i, ch := range c.curG.chans {
		if h, ok := c.curG.headers[ch.ID]; ok {
			b.WriteString(section(h) + "\n")
		}
		b.WriteString(num(i+1) + paint(accentB, "# ") + paint(cText, ch.Name) + "\n")
	}
	c.print(strings.TrimRight(b.String(), "\n"))
}

// ---------- actions ----------

func (c *client) open(ch *Channel) {
	c.flushAck()
	c.cur, c.oldest, c.lastMsg = ch, "", ""
	where := paint(cPink, "@ ") + bold(paint(cText, c.dmName(ch)))
	if g := c.gByID[ch.GuildID]; g != nil {
		where = gradient("✦ "+g.name) + paint(cMuted, "  ›  ") + paint(accentB, "# ") + bold(paint(cText, ch.Name))
		// Make sure the gateway sends us this channel's messages even in large servers.
		c.gw.send(37, map[string]any{"subscriptions": map[string]any{
			g.id: map[string]any{"typing": true, "activities": false, "threads": false,
				"channels": map[string]any{ch.ID: [][2]int{{0, 99}}}},
		}})
	}
	c.print(header(where))
	c.history(ch, "")
}

func (c *client) startCall(mode, url, who, hint string) {
	cfg, _ := os.UserConfigDir()
	_, err := os.Stat(cfg + "/lowcord/voice-profile")
	firstFallback := err != nil
	helper, err := openCallWindow(mode, url, c.token)
	if err != nil {
		c.print(warn("call: " + err.Error()))
		return
	}
	c.print(paint(cGreen, " ☎ ") + "opening call window for " + who)
	if helper {
		c.print(info("it connects on its own; if it doesn't, " + hint + ". It closes itself when the call ends"))
		return
	}
	c.print(info(hint + "; close the window to hang up"))
	if firstFallback {
		c.print(info("first call: log in to Discord once in that window; it remembers you after that"))
	}
}

func (c *client) history(ch *Channel, before string) {
	path := "/channels/" + ch.ID + "/messages?limit=30"
	if before != "" {
		path += "&before=" + before
	}
	go func() {
		var msgs []Message
		err := request(c.token, "GET", path, nil, &msgs)
		c.ui <- func() {
			if c.cur != ch {
				return
			}
			if err != nil {
				c.print(warn("history: " + err.Error()))
				return
			}
			if len(msgs) == 0 {
				c.print(info("no more messages"))
				return
			}
			var b strings.Builder
			if before != "" {
				b.WriteString(paint(cMuted, fmt.Sprintf("  ┄┄┄┄ %d older messages ┄┄┄┄", len(msgs))) + "\n")
			}
			for i := len(msgs) - 1; i >= 0; i-- {
				b.WriteString(c.fmtMsg(&msgs[i]) + "\n")
			}
			if before != "" {
				b.WriteString(paint(cMuted, "  ┄┄┄┄ end of older ┄┄┄┄") + "\n")
			}
			c.print(strings.TrimRight(b.String(), "\n"))
			c.oldest = msgs[len(msgs)-1].ID
			if before == "" {
				c.lastMsg = msgs[0].ID
				c.ack(msgs[0].ID)
			}
		}
	}()
}

func (c *client) send(text, replyTo string) {
	if c.cur == nil {
		c.print(warn("no channel open: /g then /c, or /d"))
		return
	}
	if utf8.RuneCountInString(text) > 2000 {
		c.print(warn("message too long (2000 max)"))
		return
	}
	body := map[string]any{"content": text, "nonce": nonce(), "tts": false, "flags": 0}
	if replyTo != "" {
		body["message_reference"] = map[string]string{"message_id": replyTo, "channel_id": c.cur.ID}
	}
	ch := c.cur
	go func() {
		if err := request(c.token, "POST", "/channels/"+ch.ID+"/messages", body, nil); err != nil {
			c.ui <- func() { c.print(warn("send failed: " + err.Error())) }
		}
	}()
}

// Mark read (debounced) so your phone/desktop don't show stale unreads.
func (c *client) ack(id string) {
	c.ackID = id
	if c.ackTmr == nil {
		c.ackTmr = time.AfterFunc(3*time.Second, func() { c.ui <- c.flushAck })
	}
}

func (c *client) flushAck() {
	if c.ackTmr != nil {
		c.ackTmr.Stop()
		c.ackTmr = nil
	}
	if c.ackID == "" || c.cur == nil {
		return
	}
	path := "/channels/" + c.cur.ID + "/messages/" + c.ackID + "/ack"
	c.ackID = ""
	go request(c.token, "POST", path, map[string]any{"token": nil}, nil)
}

// ---------- gateway events ----------

func (c *client) event(ev event) {
	if ev.info != "" {
		c.print(info(ev.info))
		return
	}
	switch ev.t {
	case "READY":
		c.ready(ev.ready)
	case "MESSAGE_CREATE":
		var m Message
		if json.Unmarshal(ev.d, &m) != nil {
			return
		}
		if ch := c.chans[m.ChannelID]; ch != nil {
			ch.LastMessageID = m.ID
		}
		if c.cur != nil && m.ChannelID == c.cur.ID {
			c.print(c.fmtMsg(&m))
			c.lastMsg = m.ID
			c.ack(m.ID)
			return
		}
		if m.Author.ID == c.me.ID {
			return
		}
		ch := c.chans[m.ChannelID]
		dm := m.GuildID == ""
		if !dm && !c.mentionsMe(&m) {
			return
		}
		where := "?"
		if ch != nil {
			c.notify = ch
			if dm {
				where = "@" + c.dmName(ch)
			} else if g := c.gByID[ch.GuildID]; g != nil {
				where = g.name + " #" + ch.Name
			}
		} else if g := c.gByID[m.GuildID]; g != nil {
			where = g.name + " (thread)"
		}
		c.print("\a" + paint(cYellow, "▌ ⚑ ") + bold(paint(cYellow, where)) + paint(cMuted, "  (/j to open)") + "\n" + paint(cYellow, "▌ ") + c.fmtMsg(&m))
	case "CALL_CREATE":
		var call struct {
			ChannelID string   `json:"channel_id"`
			Ringing   []string `json:"ringing"`
		}
		if json.Unmarshal(ev.d, &call) != nil {
			return
		}
		for _, id := range call.Ringing {
			if id == c.me.ID {
				if ch := c.chans[call.ChannelID]; ch != nil {
					c.ringing = ch
					c.print("\a" + paint(cGreen, "▌ ☎ ") + bold(paint(cGreen, c.dmName(ch)+" is calling you")) +
						paint(cMuted, "   /answer to pick up"))
				}
			}
		}
	case "CHANNEL_CREATE":
		var ch Channel
		if json.Unmarshal(ev.d, &ch) == nil {
			for _, u := range ch.Recipients {
				c.users[u.ID] = u
			}
			if old := c.chans[ch.ID]; old != nil {
				*old = ch
			} else {
				c.chans[ch.ID] = &ch
			}
		}
	case "CHANNEL_DELETE":
		var ch Channel
		if json.Unmarshal(ev.d, &ch) == nil {
			delete(c.chans, ch.ID)
		}
	case "GUILD_CREATE":
		var g Guild
		if json.Unmarshal(ev.d, &g) == nil && !g.Unavailable {
			var roles []string
			for _, m := range g.Members {
				if m.UserID == c.me.ID || (m.User != nil && m.User.ID == c.me.ID) {
					roles = m.Roles
				}
			}
			if old := c.gByID[g.ID]; old != nil {
				*old = *c.buildGuild(&g, roles)
			} else {
				gi := c.buildGuild(&g, roles)
				c.guilds = append(c.guilds, gi)
				c.gByID[g.ID] = gi
			}
		}
	case "GUILD_DELETE":
		var g Guild
		if json.Unmarshal(ev.d, &g) == nil && !g.Unavailable {
			delete(c.gByID, g.ID)
			for i, x := range c.guilds {
				if x.id == g.ID {
					c.guilds = append(c.guilds[:i], c.guilds[i+1:]...)
					break
				}
			}
		}
	}
}

func (c *client) ready(r *Ready) {
	c.me = r.User
	c.guilds, c.gByID, c.chans, c.dmSnap = nil, map[string]*gInfo{}, map[string]*Channel{}, nil
	for _, u := range r.Users {
		c.users[u.ID] = u
	}
	for i := range r.Guilds {
		g := &r.Guilds[i]
		if g.Unavailable {
			continue
		}
		var roles []string
		if i < len(r.MergedMembers) {
			for _, m := range r.MergedMembers[i] {
				if m.UserID == c.me.ID {
					roles = m.Roles
				}
			}
		}
		gi := c.buildGuild(g, roles)
		c.guilds = append(c.guilds, gi)
		c.gByID[gi.id] = gi
	}
	for i := range r.PrivateChannels {
		ch := r.PrivateChannels[i]
		for _, u := range ch.Recipients {
			c.users[u.ID] = u
		}
		c.chans[ch.ID] = &ch
	}
	// Re-point current selection at the fresh objects after a full reconnect.
	if c.curG != nil {
		c.curG = c.gByID[c.curG.id]
	}
	if c.cur != nil {
		if ch := c.chans[c.cur.ID]; ch != nil {
			c.cur = ch
		} else {
			c.cur = nil
		}
	}
	c.notify = nil
	first := !c.started
	c.started = true
	if first {
		c.print(okMsg(fmt.Sprintf("connected as %s  ·  %d servers  ·  %d DMs", bold(paint(userColor(c.me.ID), c.me.Name())), len(c.guilds), len(r.PrivateChannels))) + "\n" + info("start with /g (servers) or /d (DMs)"))
	} else {
		c.print(okMsg("reconnected"))
	}
	// READY is the one big allocation; give the memory back to the OS.
	go func() { time.Sleep(time.Second); debug.FreeOSMemory() }()
}

const (
	permAdmin = 1 << 3
	permView  = 1 << 10
)

func perm(s string) uint64 { v, _ := strconv.ParseUint(s, 10, 64); return v }

func (c *client) buildGuild(g *Guild, myRoles []string) *gInfo {
	gi := &gInfo{id: g.ID, name: g.Name, headers: map[string]string{}, roles: map[string]string{}}
	owner := g.OwnerID
	if g.Properties != nil {
		if gi.name == "" {
			gi.name = g.Properties.Name
		}
		if owner == "" {
			owner = g.Properties.OwnerID
		}
	}
	rolePerm := map[string]uint64{}
	for _, r := range g.Roles {
		rolePerm[r.ID] = perm(r.Permissions)
		gi.roles[r.ID] = r.Name
	}
	mine := map[string]bool{}
	base := rolePerm[g.ID] // @everyone
	for _, r := range myRoles {
		mine[r] = true
		base |= rolePerm[r]
	}
	all := owner == c.me.ID || base&permAdmin != 0 || len(g.Roles) == 0
	canSee := func(ch *Channel) bool {
		if all {
			return true
		}
		p := base
		var ra, rd uint64
		for _, o := range ch.Overwrites {
			switch {
			case o.Type == 0 && o.ID == g.ID:
				p = p&^perm(o.Deny) | perm(o.Allow)
			case o.Type == 0 && mine[o.ID]:
				ra |= perm(o.Allow)
				rd |= perm(o.Deny)
			}
		}
		p = p&^rd | ra
		for _, o := range ch.Overwrites {
			if o.Type == 1 && o.ID == c.me.ID {
				p = p&^perm(o.Deny) | perm(o.Allow)
			}
		}
		return p&permView != 0
	}

	// Copy what we keep (minus overwrites) so the parsed READY can be freed.
	cats := map[string]*Channel{}
	for i := range g.Channels {
		src := &g.Channels[i]
		ch := &Channel{ID: src.ID, Type: src.Type, GuildID: g.ID, Name: src.Name,
			ParentID: src.ParentID, Position: src.Position, LastMessageID: src.LastMessageID}
		c.chans[ch.ID] = ch
		if ch.Type == 4 {
			cats[ch.ID] = ch
		}
		if (ch.Type == 0 || ch.Type == 5) && canSee(src) {
			gi.chans = append(gi.chans, ch)
		}
		if (ch.Type == 2 || ch.Type == 13) && canSee(src) {
			gi.vchans = append(gi.vchans, ch)
		}
	}
	sort.SliceStable(gi.vchans, func(i, j int) bool { return gi.vchans[i].Position < gi.vchans[j].Position })
	catPos := func(ch *Channel) int {
		if p := cats[ch.ParentID]; p != nil {
			return p.Position
		}
		return -1
	}
	sort.SliceStable(gi.chans, func(i, j int) bool {
		a, b := gi.chans[i], gi.chans[j]
		if pa, pb := catPos(a), catPos(b); pa != pb {
			return pa < pb
		}
		if a.ParentID != b.ParentID {
			return a.ParentID < b.ParentID
		}
		return a.Position < b.Position
	})
	prev := "\x00"
	for _, ch := range gi.chans {
		if ch.ParentID != prev {
			prev = ch.ParentID
			if p := cats[ch.ParentID]; p != nil {
				gi.headers[ch.ID] = p.Name
			}
		}
	}
	return gi
}

// ---------- formatting ----------

func (c *client) dmName(ch *Channel) string {
	if ch.Name != "" {
		return ch.Name
	}
	var names []string
	for _, u := range ch.Recipients {
		names = append(names, u.Name())
	}
	if len(names) == 0 {
		for _, id := range ch.RecipientIDs {
			if u, ok := c.users[id]; ok {
				names = append(names, u.Name())
			}
		}
	}
	if len(names) == 0 {
		return "unknown"
	}
	return strings.Join(names, ", ")
}

func snowLess(a, b string) bool {
	if len(a) != len(b) {
		return len(a) < len(b)
	}
	return a < b
}

func (c *client) sortedDMs() []*Channel {
	var out []*Channel
	for _, ch := range c.chans {
		if ch.Type == 1 || ch.Type == 3 {
			out = append(out, ch)
		}
	}
	sort.Slice(out, func(i, j int) bool { return snowLess(out[j].LastMessageID, out[i].LastMessageID) })
	return out
}

func (c *client) mentionsMe(m *Message) bool {
	for _, u := range m.Mentions {
		if u.ID == c.me.ID {
			return true
		}
	}
	return m.Referenced != nil && m.Referenced.Author.ID == c.me.ID
}

var (
	reUser  = regexp.MustCompile(`<@!?(\d+)>`)
	reRole  = regexp.MustCompile(`<@&(\d+)>`)
	reChan  = regexp.MustCompile(`<#(\d+)>`)
	reEmoji = regexp.MustCompile(`<a?:(\w+):\d+>`)
	reTime  = regexp.MustCompile(`<t:(-?\d+)(?::\w)?>`)
)

func (c *client) render(m *Message) string {
	s := m.Content
	if !strings.Contains(s, "<") {
		return s
	}
	s = reUser.ReplaceAllStringFunc(s, func(x string) string {
		id := reUser.FindStringSubmatch(x)[1]
		for _, u := range m.Mentions {
			if u.ID == id {
				return "@" + u.Name()
			}
		}
		if u, ok := c.users[id]; ok {
			return "@" + u.Name()
		}
		return "@user"
	})
	s = reRole.ReplaceAllStringFunc(s, func(x string) string {
		if g := c.gByID[m.GuildID]; g != nil {
			if n, ok := g.roles[reRole.FindStringSubmatch(x)[1]]; ok {
				return "@" + n
			}
		}
		return "@role"
	})
	s = reChan.ReplaceAllStringFunc(s, func(x string) string {
		if ch := c.chans[reChan.FindStringSubmatch(x)[1]]; ch != nil {
			return "#" + ch.Name
		}
		return "#channel"
	})
	s = reEmoji.ReplaceAllString(s, ":$1:")
	s = reTime.ReplaceAllStringFunc(s, func(x string) string {
		n, _ := strconv.ParseInt(reTime.FindStringSubmatch(x)[1], 10, 64)
		return time.Unix(n, 0).Format("Jan 2 15:04")
	})
	return s
}

func oneLine(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > n {
		s = string([]rune(s)[:n]) + "…"
	}
	return s
}

func (c *client) fmtMsg(m *Message) string {
	ts := ""
	if t, err := time.Parse(time.RFC3339, m.Timestamp); err == nil {
		t = t.Local()
		if y, mo, d := t.Date(); y == time.Now().Year() && mo == time.Now().Month() && d == time.Now().Day() {
			ts = t.Format("15:04")
		} else {
			ts = t.Format("Jan 2 15:04")
		}
	}
	name := m.Author.Name()
	if m.Member != nil && m.Member.Nick != "" {
		name = m.Member.Nick
	}
	var b strings.Builder
	if m.Referenced != nil {
		b.WriteString(paint(cMuted, strings.Repeat(" ", len(ts)+1)+"╭─ ") + paint(userColor(m.Referenced.Author.ID), m.Referenced.Author.Name()) +
			paint(cMuted, " "+oneLine(c.render(m.Referenced), 50)) + "\n")
	}
	b.WriteString(paint(cMuted, ts) + paint(cMuted, " │ ") + bold(paint(userColor(m.Author.ID), name)))
	switch m.Type {
	case 7:
		b.WriteString(paint(cGreen, " joined the server"))
	case 6:
		b.WriteString(paint(cMuted, " pinned a message"))
	}
	b.WriteString(" ")
	body := c.render(m)
	b.WriteString(c.highlight(strings.ReplaceAll(body, "\n", "\n"+pad)))
	for _, a := range m.Attachments {
		b.WriteString("\n" + pad + paint(accentB, "⎘ "+a.Filename) + " " + paint(cMuted, a.URL))
	}
	for _, e := range m.Embeds {
		t := oneLine(strings.TrimSpace(e.Title+" "+e.Description), 120)
		if t != "" && !strings.Contains(body, t) {
			b.WriteString("\n" + pad + paint(accentA, "▎") + paint(cSoft, t))
		}
	}
	for _, s := range m.Stickers {
		b.WriteString(paint(cPink, " [sticker: "+s.Name+"]"))
	}
	return b.String()
}

// Fallback key reader for non-console stdin (pipes, other OSes).
func readKeysPlain(ch chan<- rune) {
	r := bufio.NewReader(os.Stdin)
	for {
		c, _, err := r.ReadRune()
		if err != nil {
			close(ch)
			return
		}
		ch <- c
	}
}
