package main

import (
	"testing"
	"time"
)

func TestRunAfterLeavingFullscreenRunsActionWithoutWindow(t *testing.T) {
	done := make(chan struct{})
	runAfterLeavingFullscreen(nil, func() { close(done) })
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("action did not run for a nil window")
	}
}

func TestRunAfterLeavingFullscreenIgnoresNilAction(t *testing.T) {
	runAfterLeavingFullscreen(nil, nil)
}
