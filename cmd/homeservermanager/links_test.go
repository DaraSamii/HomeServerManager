package main

import (
	"slices"
	"testing"

	"github.com/DaraSamii/HomeServerManager/internal/server"
)

func TestParseLinks(t *testing.T) {
	got := parseLinks(" Smart home = https://a.example:8123/x?y=1 ,Bad=javascript:alert(1),=https://b.example,No address,Empty=https://,Port=http://:80,Password=https://u:p@c.example,,Router=http://192.0.2.1")
	want := []server.Link{{Name: "Smart home", URL: "https://a.example:8123/x?y=1"}, {Name: "Router", URL: "http://192.0.2.1"}}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
	if got := parseLinks(""); got == nil || len(got) != 0 {
		t.Fatalf("empty setting: %#v", got)
	}
}
