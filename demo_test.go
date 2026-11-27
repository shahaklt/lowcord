package main

import (
	"fmt"
	"os"
	"testing"
)

// LOWCORD_DEMO=1 go test -run TestDemoRender -v  → prints a sample screen.
func TestDemoRender(t *testing.T) {
	if os.Getenv("LOWCORD_DEMO") == "" {
		t.Skip("set LOWCORD_DEMO=1")
	}
	noColor = os.Getenv("NO_COLOR") != ""
	c := &client{chans: map[string]*Channel{}, users: map[string]User{}, gByID: map[string]*gInfo{}, me: User{ID: "1", Username: "you"}}
	fmt.Print(banner())
	fmt.Println(okMsg("connected as " + bold(paint(userColor("1"), "you")) + "  ·  12 servers  ·  40 DMs"))
	fmt.Println(header(gradient("✦ My Server") + paint(cMuted, "  ›  ") + paint(accentB, "# ") + bold(paint(cText, "general"))))
	ref := &Message{Author: User{ID: "3", Username: "alice"}, Content: "anyone up for games tonight?"}
	file := Message{Author: User{ID: "5", Username: "carol"}, Content: "clip from last night", Timestamp: "2026-11-26T20:03:00Z"}
	file.Attachments = append(file.Attachments, struct {
		Filename string `json:"filename"`
		URL      string `json:"url"`
	}{"clip.mp4", "https://cdn.discordapp.com/attachments/1/2/clip.mp4"})
	for _, m := range []*Message{
		{Author: User{ID: "3", Username: "alice"}, Content: "anyone up for games tonight?", Timestamp: "2026-11-26T20:01:00Z"},
		{Author: User{ID: "4", Username: "bob"}, Content: "yeah, @you in?\nbring snacks", Timestamp: "2026-11-26T20:02:00Z", Referenced: ref},
		&file,
	} {
		fmt.Println(c.fmtMsg(m))
	}
	fmt.Println(paint(cYellow, "▌ ⚑ ") + bold(paint(cYellow, "Other Server #memes")) + paint(cMuted, "  (/j to open)"))
	fmt.Println(paint(cYellow, "▌ ") + c.fmtMsg(&Message{Author: User{ID: "7", Username: "dave"}, Content: "@you look at this", Timestamp: "2026-11-26T20:04:00Z"}))
	fmt.Println(helpText())
	fmt.Println(c.styledPrompt() + "typing here")
}
