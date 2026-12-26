package main

import (
	"log"
	"net/url"
	"strings"

	"github.com/DaraSamii/HomeServerManager/internal/server"
)

// parseLinks reads "Name=URL,Name 2=URL2". It logs and skips an incorrect entry: a typo must not stop the dashboard.
// A comma in an address must be written as %2C.
func parseLinks(s string) []server.Link {
	links := []server.Link{} // not nil: the page expects a JSON list
	for _, e := range strings.Split(s, ",") {
		if e = strings.TrimSpace(e); e == "" {
			continue
		}
		name, addr, _ := strings.Cut(e, "=")
		name, addr = strings.TrimSpace(name), strings.TrimSpace(addr)
		u, err := url.Parse(addr)
		if name == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
			log.Printf("links: ignored %q: write Name=https://address, without a password", name) // the address can contain a password
			continue
		}
		links = append(links, server.Link{Name: name, URL: addr})
	}
	return links
}
