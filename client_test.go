package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestReadyAndFormat(t *testing.T) {
	noColor = true
	readyJSON := `{"user":{"id":"1","username":"me"},"session_id":"s","resume_gateway_url":"wss://x",
	"users":[{"id":"2","username":"bob","global_name":"Bob"}],
	"guilds":[{"id":"100","name":"Srv","owner_id":"9",
	  "roles":[{"id":"100","name":"@everyone","permissions":"1024"},{"id":"200","name":"mods","permissions":"0"}],
	  "channels":[
	    {"id":"10","type":4,"name":"Chat","position":1},
	    {"id":"11","type":0,"name":"general","parent_id":"10","position":0},
	    {"id":"12","type":0,"name":"secret","parent_id":"10","position":1,"permission_overwrites":[{"id":"100","type":0,"allow":"0","deny":"1024"}]},
	    {"id":"13","type":0,"name":"modchat","parent_id":"10","position":2,"permission_overwrites":[{"id":"100","type":0,"allow":"0","deny":"1024"},{"id":"200","type":0,"allow":"1024","deny":"0"}]},
	    {"id":"14","type":2,"name":"voice"},
	    {"id":"15","type":0,"name":"rules","position":0}]}],
	"merged_members":[[{"user_id":"1","roles":["200"]}]],
	"private_channels":[{"id":"50","type":1,"recipient_ids":["2"],"last_message_id":"5"}]}`
	r := new(Ready)
	if err := json.Unmarshal([]byte(readyJSON), r); err != nil {
		t.Fatal(err)
	}
	c := &client{ui: make(chan func(), 8), chans: map[string]*Channel{}, users: map[string]User{}, gByID: map[string]*gInfo{}}
	c.ready(r)
	var names []string
	for _, ch := range c.guilds[0].chans {
		names = append(names, ch.Name)
	}
	if got := strings.Join(names, ","); got != "rules,general,modchat" {
		t.Fatalf("visible channels = %s", got)
	}
	if n := c.dmName(c.chans["50"]); n != "Bob" {
		t.Fatalf("dm name = %s", n)
	}
	m := &Message{GuildID: "100", Author: User{Username: "bob"}, Content: "hi <@1> see <#11> <:pog:123> <@&200>\nline2",
		Mentions: []User{{ID: "1", Username: "me"}}, Timestamp: "2020-01-02T03:04:05Z"}
	out := c.fmtMsg(m)
	for _, want := range []string{"@me", "#general", ":pog:", "@mods", "\n" + pad + "line2"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
	if !c.mentionsMe(m) {
		t.Fatal("mention not detected")
	}
	if g := pick(c.guilds[0].chans, "gen", func(ch *Channel) string { return ch.Name }); g == nil || g.ID != "11" {
		t.Fatal("pick by prefix failed")
	}
	t.Log(out)
}
