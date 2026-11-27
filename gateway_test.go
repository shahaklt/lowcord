package main

import (
	"errors"
	"testing"
)

// Live test: real gateway, fake token. Proves TLS + WebSocket framing +
// zlib-stream + JSON decode + heartbeat setup + identify send all work;
// Discord must answer the bogus identify with close code 4004.
func TestGatewayLive(t *testing.T) {
	g := &Gateway{token: "invalid.token.value", events: make(chan event, 8)}
	_, err := g.connect(gatewayURL)
	var ce closeErr
	if !errors.As(err, &ce) || ce.code != 4004 {
		t.Fatalf("expected close 4004, got %v", err)
	}
	t.Logf("ok: %v", err)
}

func TestRestLive(t *testing.T) {
	err := request("invalid", "GET", "/users/@me", nil, nil)
	if err == nil || err.Error() != "401: Unauthorized" {
		t.Fatalf("expected 401, got %v", err)
	}
}
