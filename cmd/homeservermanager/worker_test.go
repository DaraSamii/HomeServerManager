package main

import (
	"testing"
	"time"
)

func TestWorkersRefuseAfterStopAndAfterCrash(t *testing.T) {
	ws := &workers{accts: map[string]account{"demo": {name: "demo"}}, run: map[string]*worker{},
		failed: map[string]time.Time{"demo": time.Now()}}
	if _, err := ws.get("demo"); err == nil {
		t.Error("a worker that just crashed at start must not be restarted at once")
	}
	ws.failed["demo"] = time.Now().Add(-retryAfter)
	ws.stopAll()
	if _, err := ws.get("demo"); err == nil {
		t.Error("no worker may start after stopAll")
	}
}
