package main

import (
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// fullscreenExitGrace bounds how long a hide/close waits for macOS to finish
// leaving full screen. The system animation is well under this; the bound only
// keeps a broken transition from stranding a hidden or destroyed window.
const fullscreenExitGrace = 2 * time.Second

// runAfterLeavingFullscreen runs action once win has left macOS full screen.
//
// Hiding or closing an NSWindow while it still owns a fullscreen space leaves
// an empty black fullscreen space behind: AppKit tears the space down when the
// window finishes the exit transition, but the window is gone before that when
// it is hidden or closed mid-fullscreen. Callers therefore exit full screen
// first and defer the hide/close to the leave-full-screen callback.
func runAfterLeavingFullscreen(win *mygo.Window, action func()) {
	if action == nil {
		return
	}
	if win == nil || win.IsDestroyed() || !win.IsFullScreen() {
		action()
		return
	}
	left := make(chan struct{})
	var once sync.Once
	off := win.OnLeaveFullScreen(func() {
		once.Do(func() { close(left) })
	})
	win.SetFullScreen(false)
	go func() {
		timer := time.NewTimer(fullscreenExitGrace)
		defer timer.Stop()
		select {
		case <-left:
		case <-timer.C:
		}
		off()
		action()
	}()
}
