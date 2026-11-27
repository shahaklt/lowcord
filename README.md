<div align="center">

```
 _                                          _
| |  ___  __      __  ___   ___   _ __   __| |
| | / _ \ \ \ /\ / / / __| / _ \ | '__| / _` |
| || (_) | \ V  V / | (__ | (_) || |   | (_| |
|_| \___/   \_/\_/   \___| \___/ |_|    \__,_|
```

**A Discord client that uses about 8 MB of RAM.**

Text chat in one 7 MB executable with zero dependencies. No Electron, no framework.
Voice calls through a bare 3 MB WebView2 helper that only exists while you're on a call.

</div>

---

## What it looks like

```
╭──────────────────────────────────
│ ✦ My Server  ›  # general
╰──────────────────────────────────
15:01 │ alice anyone up for games tonight?
      ╭─ alice anyone up for games tonight?
15:02 │ bob yeah, @you in?
        bring snacks
15:03 │ carol clip from last night
        ⎘ clip.mp4 https://cdn.discordapp.com/attachments/1/2/clip.mp4
▌ ⚑ Other Server #memes  (/j to open)
▌ 15:04 │ dave @you look at this
#general ❯ _
```

In a real terminal it's in truecolor: a violet-to-cyan accent gradient, a stable color per username, and pings to you highlighted in yellow. Set `NO_COLOR=1` for plain text.

---

## The numbers

Measured on Windows 11 with a Go 1.27 build:

| | lowcord |
|---|---|
| RAM (working set), idle | **~8 MB** |
| Go heap in use | **~1 MB** |
| CPU while idle | **0%** (no timers except the gateway heartbeat every ~41 s) |
| OS threads | 6 |
| Binary | 7 MB, statically linked, no installer, no runtime |
| Startup to prompt | instant; time to "connected" is network-bound |
| Third-party dependencies | **0** (Go standard library only) |
| Voice | separate 3 MB helper that only runs during a call |

For context, the official Discord desktop app is an Electron app: a full Chromium browser plus Node.js running Discord's web client. It typically sits at several hundred MB of RAM spread over multiple processes and keeps a GPU process alive to render animations, avatars, and video previews you may not care about.

Run `/mem` inside lowcord to see its own numbers live.

---

## Why it's this small

Most "lightweight" Discord clients are still a UI framework wrapped around a Discord library wrapped around an HTTP library wrapped around a WebSocket library. Each layer keeps its own caches, buffers, and abstractions. lowcord removes the layers.

### 1. No UI framework. It doesn't redraw anything.

Full-screen TUIs (tview, ratatui, ncurses) hold a model of the whole screen and repaint it on every event: resize, scroll, new message, presence update. That's a render loop.

lowcord is **line-based**, like `irssi` without the windows. A new message gets **appended** to your terminal as one line, and the terminal's own scrollback does the rest. The only thing lowcord ever redraws is the single line you're typing on. No screen buffer, no diffing, no layout engine.

### 2. A WebSocket client in ~150 lines instead of a library

The gateway connection is a hand-written RFC 6455 client on top of Go's `crypto/tls`. Data frames aren't buffered into "messages" at all: their payloads are **streamed straight into the decompressor** with `io.CopyN`. A 5 MB startup payload never exists as a single 5 MB WebSocket message in memory.

### 3. Compressed stream → decompressor → JSON decoder, with no copies in between

lowcord connects with `compress=zlib-stream`, so Discord sends one continuous zlib stream for the whole session. That's 5–10× less data over the network than raw JSON. The pipeline is:

```
TLS socket → frame parser → io.Pipe → zlib reader → json.Decoder → event
```

Each stage pulls from the one before it. Nothing gets reassembled, concatenated, or copied into an intermediate buffer.

### 4. Asking Discord for less data

When a user account logs in, Discord sends a `READY` payload describing every server, channel, role, member, presence, setting, and read state. For an active account that's megabytes of JSON. lowcord sets **gateway capability flags** that tell Discord to send less:

| Flag | Effect |
|---|---|
| `DEDUPE_USER_OBJECTS` | Each user is sent once, not once per server/DM they appear in |
| `PRIORITIZED_READY_PAYLOAD` | Members and presences are pushed to a separate follow-up event, which lowcord ignores |
| `USER_SETTINGS_PROTO` | Drops the large legacy settings JSON blob |
| `LAZY_USER_NOTES` | Drops your notes about other users |
| `NO_AFFINE_USER_IDS` | No presence/member sync for "implicit" relationships |
| `DEBOUNCE_MESSAGE_REACTIONS` | Reactions arrive batched instead of one event each |

### 5. Decode only what gets shown

Go's `encoding/json` skips unknown fields without allocating for them. lowcord's structs contain **only the fields it displays**: a message is author, content, timestamp, mentions, attachments, embeds title, and reply. There's no `avatar`, `banner`, `flags`, `components`, or `reactions`.

Every event lowcord doesn't use (presence updates, typing, voice state, member list updates, reactions, and dozens more) gets **dropped right after the 4-field envelope is read**. It's never parsed.

### 6. Build an index, then hand the memory back

After `READY` is parsed, lowcord copies out a tiny index (server names, visible text channels, DM list, user names) and drops everything else. It then calls `debug.FreeOSMemory()` to return the freed pages to the OS. Resident memory falls back to single-digit MB even after a multi-MB startup payload. The GC runs at `GOGC=50` and with `GOMAXPROCS=2` to keep the heap and thread count tight.

### 7. No message cache

Discord's own client keeps every message you've scrolled past in memory. lowcord keeps **none**. Opening a channel fetches the last 30 messages over REST and prints them. `/m` fetches 30 older. After that they live in your terminal's scrollback, which is memory your terminal was going to use anyway.

### 8. Permissions are computed locally

Channels you can't see are hidden by running Discord's permission algorithm locally: @everyone role, your roles, then the role and member overwrites for each channel. No API call, and no 403s when you try to open a channel you can't read.

---

## How it compares

| | lowcord | Official app | Full-screen TUI clients |
|---|---|---|---|
| Runtime | native binary | Electron (Chromium + Node) | native or Python |
| RAM | ~8 MB | hundreds of MB | tens of MB (e.g. Concord documents ~20–40 MB) |
| Rendering | append-only lines | GPU-composited web UI | full-screen repaint loop |
| Images / avatars / GIFs | no (links only) | yes | some (inline images) |
| Voice | yes, through a bare call window that runs only during calls | yes, always loaded | rarely / partial |
| Install | one exe | installer + auto-updater | package manager / pip / cargo |

**When lowcord is the best option:** you want to read and send messages without Discord eating RAM, CPU, or GPU. That might be next to a game, on an old laptop, over SSH, on a low-power machine, or just because you'd rather Discord be a quiet terminal tab than an app.

**When it isn't:** you want video, screen share, inline images, reactions, or threads. Use the official client for those.

Alternatives worth knowing: [endcord](https://github.com/sparklost/endcord) (Python/ncurses, feature-rich), [Concord](https://docs.rs/crate/concord) (Rust/ratatui), Discordo (Go/tview). All three are full TUIs with more features and a bigger footprint.

---

## Install

### Windows
Download `lowcord.exe` and `lowcord-call.exe` from [Releases](../../releases) and put them **in the same folder**. Run `lowcord.exe`. To be able to type `lowcord` anywhere, add that folder to your PATH. `lowcord-call.exe` is only needed for voice calls.

### Build from source (any OS)
```
go build -trimpath -ldflags "-s -w" -o lowcord.exe .
go build -trimpath -ldflags "-s -w -H windowsgui" -o lowcord-call.exe ./cmd/lowcord-call   # Windows, for calls
```
Requires Go 1.22+. The main client uses only the standard library. On Linux/macOS, raw terminal input goes through `stty`.

---

## Usage

On first launch lowcord asks for your Discord token:

1. Open **discord.com** in a browser and log in.
2. Press **F12** and go to the **Network** tab.
3. Click any request to `/api/...` and copy the **`Authorization`** request header.

On Windows the token is encrypted with **DPAPI**, so only your Windows user account can decrypt it. It's stored at `%APPDATA%\lowcord\token.bin`. You can also pass it as the `DISCORD_TOKEN` environment variable. `/logout` deletes the saved token.

### Commands

```
navigate
  /g              list servers
  /g <n|name>     pick a server and list its channels
  /c <n|name>     open a channel (/c alone re-lists)
  /d [n|name]     list DMs by recent activity / open one
  /j              jump to the last mention or DM

chat
  <text>          send to the open channel   (//x sends a literal /x)
  /r <text>       reply to the latest message
  /m              load older messages

misc
  /mem            show memory use
  /clear          clear the screen
  /logout         forget saved token and quit
  /q              quit (Ctrl+C works too)
```

Names match by prefix or substring, so `/g myser` and `/c gen` both work. Numbers refer to the last list printed.

**Keys:** Backspace · Ctrl+W delete word · Ctrl+U or Esc clear line.

**Notifications:** DMs and @mentions from other channels print as a yellow line with a terminal bell. `/j` jumps to that channel.

**Read state:** opening a channel and receiving messages in it marks them read (debounced to one request every 3 s), so your phone doesn't show stale unread badges.

### Voice calls

```
voice
  /call [n|name]  call the open DM, or a DM by number/name
  /vc [n|name]    list / join voice channels in the current server
  /answer         pick up the last incoming call
  /mic [name]     pick the call mic by name (e.g. /mic c920); /mic default resets
  /mictest        open the call mic for 4 s: shows the device and a level meter
```

If people can't hear you, run `/mictest`. Calls use the Windows default mic unless you set one with `/mic`, and on PCs with a headset, a webcam, and virtual mixers, the default is often not the mic you're talking into.

When someone calls you, lowcord prints a green `☎ <name> is calling you` line with a bell.

### Environment variables

| Variable | Effect |
|---|---|
| `DISCORD_TOKEN` | use this token instead of the saved one |
| `NO_COLOR` | plain text, no ANSI colors |
| `LOWCORD_BUILD` | override the client build number sent to Discord |
| `LOWCORD_BROWSER` | Chromium-based browser to use when `lowcord-call.exe` isn't present |

---

## How voice works (and why it's done this way)

Since March 2026 every Discord call, DMs included, **requires DAVE**, Discord's end-to-end encryption built on the MLS protocol. Joining a call natively takes:

- the DAVE/MLS key exchange (Discord ships it as a C++ library; no pure-Go version exists),
- the Opus audio codec,
- live microphone capture and speaker playback,
- the voice gateway and an encrypted RTP media path.

Compiling all that into lowcord would add a C++ toolchain to the build, make the binary several times larger, and keep audio code loaded even when you're only texting. So lowcord hands calls to **`lowcord-call.exe`**:

- It's a **bare Win32 window with a WebView2 control**. WebView2 is the Chromium engine that already ships with Windows 11, so nothing gets downloaded or installed.
- There's **no browser around it**: no tabs, address bar, extensions, sync, history, autofill, devtools, or context menu. It loads one Discord page and nothing else.
- Your **token is passed in through the environment** (never on the command line) and put into the page, so there's no separate login.
- **Microphone access is pre-granted**, so there's no permission prompt, and the mic you chose with `/mic` is used. (The WebView2 binding's per-permission lookup is broken upstream, so the window allows everything at the WebView2 level and switches off notifications in the page. It only ever loads discord.com.)
- It **presses the call/join button for you**, and **exits on its own when the call ends**. Between calls it uses **0 MB**, because it isn't running.

Discord's web client runs DAVE in WebAssembly with WebRTC encoded transforms. Both were verified working inside the helper.

### Squeezing the call window

Lighter engines (Servo, Ladybird, NetSurf, WebKitGTK builds) can't run Discord's web app or WebRTC, so Chromium is the floor. Everything Chromium does on top of that is switched off, and the cost was measured on Windows 11 (private memory, all processes, Discord loaded):

| Setup | Memory |
|---|---|
| Normal Chrome app window | ~620 MB, 12 processes |
| WebView2, default engine settings | ~450 MB, 8 processes |
| **lowcord-call (tuned)** | **~325 MB**, 8 processes |

The tuning:
- **One renderer process** (`--renderer-process-limit=1`) and **no GPU compositing** (`--disable-gpu`). It's a voice window.
- **Background services off:** component updater, background networking, domain reliability, crash reporter uploads, translate, media router, optimization hints, autofill server, spare renderer, SmartScreen, and Edge shopping/UI features.
- **V8 tuned for size:** `--optimize-for-size --no-opt --no-maglev --lazy-feedback-allocation --max-lazy`, with a 256 MB heap cap. This saves about 125 MB per call. V8's `--lite-mode` would save more, but it **removes WebAssembly**, which breaks DAVE. That was tested and rejected.

Most of the remaining ~225 MB is Discord's own web app JavaScript, which no shell can avoid.

If `lowcord-call.exe` is missing, or you're not on Windows, lowcord falls back to an `--app` window in Edge/Chrome/Brave/Chromium with the same flags and a dedicated profile. In that mode you log in once and press the call button yourself.

## Architecture

```
gateway.go       WebSocket (RFC 6455) + zlib-stream + heartbeat/resume/reconnect
rest.go          REST calls with web-client headers, 429 handling
types.go         the only fields lowcord ever decodes
main.go          event loop, commands, permission calc, message rendering
theme.go         truecolor palette, gradient banner, box headers
call.go          launches the call window (helper or browser fallback)
cmd/lowcord-call bare WebView2 host for calls (only file with a dependency: go-webview2)
term_windows.go  raw console input (ReadConsoleW), VT output, DPAPI token storage
term_other.go    stty-based fallback for Linux/macOS
```

**Concurrency:** one goroutine reads the gateway, one reads the keyboard, and short-lived goroutines handle REST calls. The main goroutine owns all state, and the others send it events or closures over channels. No locks around client state.

**Resilience:** the client implements heartbeat ACK tracking (it detects zombie connections), resuming via `resume_gateway_url`, op 7 reconnect, op 9 invalid-session handling, exponential backoff up to 30 s, and fatal handling of auth failures (4004 clears the bad token).

**Large servers:** when you open a channel in a big server, lowcord sends a guild subscription (op 37) so Discord actually delivers that channel's messages live.

---

## ⚠️ Terms of Service

Logging into a **user account** with anything other than the official client goes against Discord's Terms of Service, and Discord [states](https://support.discord.com/hc/articles/115002192352) that automating user accounts can lead to termination. In practice, enforcement against plain chat clients that don't automate anything is rare, but it's not zero. **Use at your own risk.**

lowcord keeps the risk low by behaving like a person on the web client:
- It identifies as Chrome on Windows, with the same `X-Super-Properties` and headers.
- It **only acts when you type**. No automation, no scraping, no bulk requests.
- It uses the same endpoints and gateway flow as the official web client.

Never paste your token into tools you haven't read. lowcord's token-handling code is about 40 lines in `term_windows.go`, and it only ever sends the token to `discord.com` and `gateway.discord.gg`.

---

## Not supported (by design)

Native in-terminal voice, video and screen share, images/GIF rendering, reactions UI, threads, forums, editing/deleting, typing indicators, member lists, and presence display.

DAVE has been mandatory for all calls [since March 2026](https://support.discord.com/hc/en-us/articles/38025123604631-Minimum-Client-Version-Requirements-for-Voice-Chat); see "How voice works" above.

---

## Credits

Gateway behavior is based on the community-maintained [Discord Userdoccers](https://docs.discord.food) documentation and Discord's official [API docs](https://github.com/discord/discord-api-docs).

## License

MIT
