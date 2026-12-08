package main

import (
	"fmt"
	"log"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/protocol"
)

const (
	maxConcurrentSessionTabs  = 8
	recommendedMaxDesktopTabs = 4
	bgVideoPauseGrace         = 3 * time.Second
)

const (
	tabAudioModeAuto      int32 = 0
	tabAudioModeForceOn   int32 = 1
	tabAudioModeForceMute int32 = -1
)

func (a *app) activeSessionList() []*controllerSession {
	if a == nil {
		return nil
	}
	if len(a.sessions) > 0 {
		return a.sessions
	}
	if a.session != nil {
		return []*controllerSession{a.session}
	}
	return nil
}

func (a *app) hasSession(cs *controllerSession) bool {
	if a == nil || cs == nil {
		return false
	}
	if a.session == cs {
		return true
	}
	for _, s := range a.sessions {
		if s == cs {
			return true
		}
	}
	return false
}

func (a *app) isActiveSession(cs *controllerSession) bool {
	return a != nil && cs != nil && a.session == cs
}

func (a *app) sessionByID(id string) *controllerSession {
	if a == nil || id == "" {
		return nil
	}
	for _, s := range a.activeSessionList() {
		if s != nil && s.id == id {
			return s
		}
	}
	return nil
}

func (a *app) sessionsForDevice(deviceID string) []*controllerSession {
	if a == nil || deviceID == "" {
		return nil
	}
	var out []*controllerSession
	for _, s := range a.activeSessionList() {
		if s != nil && s.targetID == deviceID && !s.ended.Load() && !s.closed.Load() {
			out = append(out, s)
		}
	}
	return out
}

func (a *app) sessionCountForDevice(deviceID string) int {
	return len(a.sessionsForDevice(deviceID))
}

func (a *app) hasLiveSessionForDevice(deviceID string) bool {
	return a.sessionCountForDevice(deviceID) > 0
}

func (a *app) totalSessionCount() int {
	return len(a.activeSessionList())
}

func (a *app) recordPeerCapabilities(deviceID string, caps []string) {
	if a == nil || deviceID == "" || len(caps) == 0 {
		return
	}
	a.peerCapsMu.Lock()
	if a.peerCaps == nil {
		a.peerCaps = make(map[string][]string)
	}
	copied := append([]string(nil), caps...)
	a.peerCaps[deviceID] = copied
	a.peerCapsMu.Unlock()
}

func (a *app) deviceSupportsMultiSession(deviceID string) bool {
	if a == nil || deviceID == "" {
		return false
	}
	for _, s := range a.sessionsForDevice(deviceID) {
		if s.peerMultiSession.Load() {
			return true
		}
	}
	a.peerCapsMu.RLock()
	caps := a.peerCaps[deviceID]
	a.peerCapsMu.RUnlock()
	return protocol.HasCapability(caps, protocol.CapabilityMultiSession)
}

func (a *app) checkNewTabPolicy(device client.Device, sessionKind string) (focusExisting *controllerSession, blockedMsg string, warnMsg string) {
	kind := protocol.NormalizeSessionKind(sessionKind)
	existingForHost := a.sessionsForDevice(device.ID)
	if len(existingForHost) > 0 {
		if kind == protocol.SessionKindDesktop {
			for _, s := range existingForHost {
				if s.sessionKind() == protocol.SessionKindDesktop {
					return s, "", ""
				}
			}
		}
		if !a.deviceSupportsMultiSession(device.ID) {
			return existingForHost[0], tr("This host version does not support multiple simultaneous sessions yet. Upgrade the remote host to enable same-host multi-tab."), ""
		}
	}
	all := a.activeSessionList()
	if len(all) >= maxConcurrentSessionTabs {
		return nil, trf("Maximum %d concurrent tabs reached. Close an existing tab first.", maxConcurrentSessionTabs), ""
	}
	if kind == protocol.SessionKindDesktop {
		desktopCount := 0
		for _, s := range all {
			if s != nil && !s.ended.Load() && !s.closed.Load() && s.sessionKind() == protocol.SessionKindDesktop {
				desktopCount++
			}
		}
		if desktopCount >= recommendedMaxDesktopTabs {
			warnMsg = trf("More than %d concurrent desktop tabs may affect performance.", recommendedMaxDesktopTabs)
		}
	}
	return nil, "", warnMsg
}

func (cs *controllerSession) isActiveTab() bool {
	if cs == nil {
		return false
	}
	if cs.activeTab.Load() {
		return true
	}
	if cs.app == nil {
		return true
	}
	return len(cs.app.sessions) == 0 && (cs.app.session == nil || cs.app.session == cs)
}

func (cs *controllerSession) effectiveAudioAudible() bool {
	if cs == nil || cs.isNonDesktopMode() {
		return false
	}
	switch cs.tabAudioOverride.Load() {
	case tabAudioModeForceOn:
		return true
	case tabAudioModeForceMute:
		return false
	default:
		return cs.isActiveTab()
	}
}

func (cs *controllerSession) applyEffectiveAudioMute() {
	if cs == nil || cs.isNonDesktopMode() {
		return
	}
	audible := cs.effectiveAudioAudible()
	if cs.systemPlayer != nil {
		cs.systemPlayer.SetMuted(!audible || !cs.audioSystemOn.Load())
	}
	if cs.micPlayer != nil {
		cs.micPlayer.SetMuted(!audible || !cs.audioMicOn.Load())
	}
}

func (cs *controllerSession) toggleTabAudioMute() {
	if cs == nil || cs.isNonDesktopMode() {
		return
	}
	if cs.effectiveAudioAudible() {
		cs.tabAudioOverride.Store(tabAudioModeForceMute)
	} else if cs.isActiveTab() {
		cs.tabAudioOverride.Store(tabAudioModeAuto)
	} else {
		cs.tabAudioOverride.Store(tabAudioModeForceOn)
	}
	cs.applyEffectiveAudioMute()
	cs.markUIStateDirty()
	if cs.app != nil {
		cs.app.tabsVersion.Add(1)
		cs.app.invalidateSessionWindow()
	}
}

func (cs *controllerSession) scheduleBackgroundVideoPause() {
	if cs == nil || cs.isNonDesktopMode() || cs.closed.Load() || cs.ended.Load() {
		return
	}
	cs.bgPauseMu.Lock()
	if cs.bgPauseTimer != nil {
		cs.bgPauseTimer.Stop()
	}
	cs.bgPauseTimer = time.AfterFunc(bgVideoPauseGrace, func() {
		if cs.closed.Load() || cs.ended.Load() || cs.isActiveTab() {
			return
		}
		cs.pauseBackgroundVideoNow()
	})
	cs.bgPauseMu.Unlock()
}

func (cs *controllerSession) pauseBackgroundVideoNow() {
	if cs == nil || cs.isNonDesktopMode() {
		return
	}
	cs.bgPauseMu.Lock()
	if cs.closed.Load() || cs.ended.Load() || cs.isActiveTab() {
		cs.bgPauseMu.Unlock()
		return
	}
	if cs.bgVideoPaused.Swap(true) {
		cs.bgPauseMu.Unlock()
		return
	}
	if cs.peerVideoPause.Load() {
		paused := true
		_ = cs.sendControlMsg(protocol.ControlMessage{
			Type:    protocol.ControlVideoPause,
			Enabled: &paused,
		})
	}
	cs.bgPauseMu.Unlock()
	go cs.syncVideoDecoder()
	if cs.app != nil {
		cs.app.tabsVersion.Add(1)
		cs.app.invalidateSessionWindow()
	}
}

func (cs *controllerSession) cancelBackgroundVideoPauseAndResume() {
	if cs == nil || cs.isNonDesktopMode() {
		return
	}
	cs.bgPauseMu.Lock()
	if cs.bgPauseTimer != nil {
		cs.bgPauseTimer.Stop()
		cs.bgPauseTimer = nil
	}
	if !cs.bgVideoPaused.Swap(false) {
		cs.bgPauseMu.Unlock()
		return
	}
	if cs.peerVideoPause.Load() {
		paused := false
		_ = cs.sendControlMsg(protocol.ControlMessage{
			Type:    protocol.ControlVideoPause,
			Enabled: &paused,
		})
	}
	cs.bgPauseMu.Unlock()
	go cs.syncVideoDecoder()
	cs.mu.Lock()
	track := cs.remoteVideoTrack
	cs.mu.Unlock()
	if track != nil {
		cs.requestVideoKeyframe(track)
	}
	if cs.app != nil {
		cs.app.tabsVersion.Add(1)
	}
}

func (a *app) addSessionTab(cs *controllerSession, replaceID string) {
	if a == nil || cs == nil {
		return
	}
	// Migrate legacy single-session into slice if needed.
	if len(a.sessions) == 0 && a.session != nil && a.session != cs {
		a.sessions = []*controllerSession{a.session}
	}
	replaced := false
	if replaceID != "" {
		for i, existing := range a.sessions {
			if existing != nil && existing.id == replaceID {
				if existing != cs {
					if existing.connectCancel != nil {
						existing.connectCancel()
					}
					existing.mu.Lock()
					existing.reconnectPIN = ""
					existing.mu.Unlock()
					existing.close()
				}
				a.sessions[i] = cs
				replaced = true
				break
			}
		}
	}
	if !replaced {
		a.sessions = append(a.sessions, cs)
	}
	a.tabsVersion.Add(1)
	a.activateSessionTab(cs.id)
}

func (a *app) activateSessionTab(id string) {
	if a == nil || id == "" {
		return
	}
	var next *controllerSession
	for _, s := range a.sessions {
		if s != nil && s.id == id {
			next = s
			break
		}
	}
	if next == nil {
		return
	}
	prev := a.session
	if prev != nil && prev != next {
		prev.activeTab.Store(false)
		prev.sessionWinFocused.Store(false)
		prev.bitrateSliderDirty = false
		prev.closeAllSessionPopovers()
		prev.releaseAll()
		prev.applyEffectiveAudioMute()
		prev.scheduleBackgroundVideoPause()
		prev.markUIStateDirty()
	}
	a.session = next
	a.activeSessionID = next.id
	next.activeTab.Store(true)
	focused := a.sessionWinFocused.Load()
	next.sessionWinFocused.Store(focused)
	next.cancelBackgroundVideoPauseAndResume()
	next.applyEffectiveAudioMute()
	if focused && !next.isNonDesktopMode() {
		next.wakeClipboardSync()
	}
	if next.isShellMode() && next.term != nil {
		next.term.mu.Lock()
		next.term.focusPending = true
		next.term.mu.Unlock()
	}
	if next.isAgentMode() && next.agent != nil {
		next.agent.mu.Lock()
		if next.agent.viewMode == 1 {
			next.agent.ptyFocusPending = true
		}
		next.agent.mu.Unlock()
	}
	next.markUIStateDirty()
	a.tabsVersion.Add(1)
	a.syncWinKeyHookTarget()
	a.syncSessionWindowTitle()
	a.invalidateSessionWindow()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) selectSessionTabByIndex(idx int) {
	if a == nil || idx < 0 {
		return
	}
	list := a.activeSessionList()
	if idx >= len(list) || list[idx] == nil {
		return
	}
	a.activateSessionTab(list[idx].id)
}

func (a *app) cycleSessionTab(delta int) {
	if a == nil || delta == 0 {
		return
	}
	list := a.activeSessionList()
	if len(list) <= 1 {
		return
	}
	curIdx := 0
	for i, s := range list {
		if s == a.session {
			curIdx = i
			break
		}
	}
	nextIdx := (curIdx + delta) % len(list)
	if nextIdx < 0 {
		nextIdx += len(list)
	}
	a.activateSessionTab(list[nextIdx].id)
}

func (a *app) closeSessionTab(id string) {
	if a == nil {
		return
	}
	if id == "" && a.session != nil {
		id = a.session.id
	}
	if id == "" {
		a.closeAllSessions()
		return
	}
	idx := -1
	var target *controllerSession
	for i, s := range a.sessions {
		if s != nil && s.id == id {
			idx = i
			target = s
			break
		}
	}
	if target == nil {
		if a.session != nil && a.session.id == id {
			target = a.session
		} else {
			return
		}
	}
	wasActive := a.session == target
	if target.connectCancel != nil {
		target.connectCancel()
		target.connectCancel = nil
	}
	target.activeTab.Store(false)
	target.sessionWinFocused.Store(false)
	target.mu.Lock()
	target.reconnectPIN = ""
	target.mu.Unlock()
	target.close()

	if idx >= 0 {
		a.sessions = append(a.sessions[:idx], a.sessions[idx+1:]...)
	}
	if len(a.sessions) == 0 {
		a.session = nil
		a.activeSessionID = ""
		a.sessionClosePromptOpen = false
		a.tabsVersion.Add(1)
		a.stopAppWinKeyHook()
		if window := a.sessionWin.Swap(nil); window != nil {
			runAfterLeavingFullscreen(window, window.Destroy)
		}
		a.status = "Disconnected"
		if a.win != nil {
			a.win.Invalidate()
		}
		return
	}
	if len(a.sessions) <= 1 {
		a.sessionClosePromptOpen = false
	}
	a.tabsVersion.Add(1)
	if wasActive {
		nextIdx := idx
		if nextIdx >= len(a.sessions) {
			nextIdx = len(a.sessions) - 1
		}
		if nextIdx < 0 {
			nextIdx = 0
		}
		a.session = nil
		a.activateSessionTab(a.sessions[nextIdx].id)
	} else {
		a.syncSessionWindowTitle()
		a.invalidateSessionWindow()
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) closeAllSessions() {
	if a == nil {
		return
	}
	cancelledStart := a.cancelPendingStart()
	list := append([]*controllerSession(nil), a.activeSessionList()...)
	a.sessions = nil
	a.session = nil
	a.activeSessionID = ""
	a.sessionClosePromptOpen = false
	a.tabsVersion.Add(1)
	a.stopAppWinKeyHook()
	for _, cs := range list {
		if cs == nil {
			continue
		}
		if cs.connectCancel != nil {
			cs.connectCancel()
			cs.connectCancel = nil
		}
		cs.activeTab.Store(false)
		cs.sessionWinFocused.Store(false)
		cs.close()
	}
	if window := a.sessionWin.Swap(nil); window != nil {
		runAfterLeavingFullscreen(window, window.Destroy)
	}
	if cancelledStart || len(list) > 0 {
		a.busy = false
		a.status = "Disconnected"
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) markSessionTabEnded(cs *controllerSession, errMsg, appStatus, csStatus string, canRetryTURN bool) {
	if a == nil || cs == nil {
		return
	}
	if !a.hasSession(cs) {
		return
	}
	// Single-session mode preserves classic behavior: close window and surface notice in workbench.
	if len(a.activeSessionList()) <= 1 {
		if csStatus != "" {
			cs.status = csStatus
		}
		a.closeSessionTab(cs.id)
		if appStatus != "" {
			a.status = appStatus
		}
		if errMsg != "" {
			a.err = errMsg
		}
		return
	}
	// Multi-tab mode: keep the failed/ended tab in place with inline retry/close actions
	// so other concurrent tabs remain completely uninterrupted.
	cs.connecting.Store(false)
	cs.ended.Store(true)
	if csStatus != "" {
		cs.status = csStatus
	} else if errMsg != "" {
		cs.status = errMsg
	}
	cs.endTitle = appStatus
	if cs.endTitle == "" {
		cs.endTitle = tr("Session ended")
	}
	cs.endReason = errMsg
	if cs.endReason == "" {
		cs.endReason = cs.status
	}
	cs.endCanRetryTURN = canRetryTURN && !cs.forceRelay
	if savedPIN := cs.getUnattendedPIN(); savedPIN != "" {
		cs.mu.Lock()
		cs.reconnectPIN = savedPIN
		cs.mu.Unlock()
	}
	cs.close()
	cs.markUIStateDirty()
	a.tabsVersion.Add(1)
	a.syncWinKeyHookTarget()
	a.invalidateSessionWindow()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *app) reconnectSessionTab(cs *controllerSession, forceTURN bool) {
	if a == nil || cs == nil {
		return
	}
	replaceID := cs.id
	targetID := cs.targetID
	pin := cs.getUnattendedPIN()
	if pin == "" {
		cs.mu.Lock()
		pin = cs.reconnectPIN
		cs.mu.Unlock()
	}
	guestMode := cs.guestMode
	kind := cs.sessionKind()
	shellID := cs.activeShellID()
	if shellID == "" {
		shellID = cs.initialShellID
	}
	targetDev := client.Device{
		ID:        cs.targetID,
		Name:      cs.targetName,
		Platform:  cs.targetPlatform,
		PublicKey: cs.targetPublicKey,
		Online:    true,
	}
	guestLocalID := cs.getLocalID()
	guestAPI := cs.guestClient

	a.pendingShellID = shellID
	if guestMode {
		a.startSessionInTab(sessionStartParams{
			attempt:         1,
			targetOverride:  &targetDev,
			pinOverride:     pin,
			unattended:      pin != "",
			sessionKind:     kind,
			replaceTabID:    replaceID,
			forceGuestMode:  true,
			guestLocalID:    guestLocalID,
			guestClient:     guestAPI,
			forceRelayState: forceTURN,
		})
		return
	}
	a.startSessionInTab(sessionStartParams{
		attempt:         1,
		targetID:        targetID,
		pinOverride:     pin,
		unattended:      pin != "",
		sessionKind:     kind,
		replaceTabID:    replaceID,
		forceRelayState: forceTURN,
	})
}

func (a *app) ensureSessionWindow(title string) {
	if a == nil {
		return
	}
	if strings.TrimSpace(title) == "" {
		title = "DeskPeer"
	}
	if existing := a.sessionWin.Load(); existing != nil {
		a.syncSessionWindowTitle()
		existing.Focus()
		existing.Update(func() {})
		return
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:                title,
		StateKey:             "deskpeer-session",
		TitleBarStyle:        mygo.TitleBarHidden,
		TitleBarHeight:       40,
		TrafficLightPosition: &mygo.Point{X: 16, Y: 13},
		BackgroundColor:      a.sessionWindowBackgroundColor(),
		Width:                1440, Height: 886, MinWidth: 720, MinHeight: 480,
		Content: ui.View(a.sessionView),
	})
	win.SetWindowButtonsTheme(themeSourceForAppearance(a.appearance))
	win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting.Load() {
			return
		}
		if len(a.activeSessionList()) > 1 {
			e.PreventDefault()
			a.sessionClosePromptOpen = true
			a.tabsVersion.Add(1)
			win.Invalidate()
			return
		}
		if win.IsFullScreen() {
			// Closing a window that still owns a fullscreen space strands that
			// space as an empty black screen; leave full screen first.
			e.PreventDefault()
			runAfterLeavingFullscreen(win, win.Destroy)
		}
	})
	win.OnClosed(func() {
		a.sessionWinFocused.Store(false)
		a.reconcileFullscreenChrome(false)
		if a.sessionWin.CompareAndSwap(win, nil) {
			a.closeAllSessions()
		}
	})
	win.OnFocus(func() {
		a.sessionWinFocused.Store(true)
		if cur := a.session; cur != nil {
			cur.onSessionWindowFocus()
		}
		a.syncWinKeyHookTarget()
	})
	win.OnBlur(func() {
		a.sessionWinFocused.Store(false)
		if cur := a.session; cur != nil {
			cur.onSessionWindowBlur()
		}
		a.syncWinKeyHookTarget()
	})
	a.sessionWinFocused.Store(true)
	if cur := a.session; cur != nil && !cur.closed.Load() {
		cur.sessionWinFocused.Store(true)
		if !cur.isNonDesktopMode() {
			cur.wakeClipboardSync()
		}
	}
	a.sessionWin.Store(win)
	a.syncSessionWindowTheme()
	a.syncSessionWindowTitle()
	a.syncWinKeyHookTarget()
}

func (a *app) syncSessionWindowTitle() {
	if a == nil {
		return
	}
	win := a.sessionWin.Load()
	if win == nil {
		return
	}
	title := "DeskPeer"
	if a.session != nil && strings.TrimSpace(a.session.targetName) != "" {
		title = "DeskPeer — " + a.session.targetName
	}
	if n := len(a.activeSessionList()); n > 1 {
		title = fmt.Sprintf("%s (%d)", title, n)
	}
	win.SetTitle(title)
}

func (a *app) invalidateSessionWindow() {
	if a == nil {
		return
	}
	if win := a.sessionWin.Load(); win != nil {
		win.Invalidate()
	}
}

func (a *app) confirmCloseAllSessionTabs() {
	a.sessionClosePromptOpen = false
	a.closeAllSessions()
}

func (a *app) cancelCloseAllSessionTabs() {
	a.sessionClosePromptOpen = false
	a.tabsVersion.Add(1)
	a.invalidateSessionWindow()
}

func (a *app) focusWorkbenchForNewTab() {
	if a == nil {
		return
	}
	if a.win != nil {
		a.win.Show()
		a.win.Focus()
	}
}

func (a *app) focusSessionWindow() {
	if a == nil {
		return
	}
	if win := a.sessionWin.Load(); win != nil {
		win.Show()
		win.Focus()
	}
}

func (a *app) registerTabNavigationShortcuts(c *ui.Context, cs *controllerSession) {
	if a == nil || c == nil {
		return
	}
	c.OnWindowShortcut(ui.Ctrl, ui.KeyTab, func() {
		if c.ShortcutRepeated() || (cs != nil && cs.isIMEComposing()) {
			return
		}
		a.cycleSessionTab(1)
	})
	c.OnWindowShortcut(ui.Ctrl|ui.Shift, ui.KeyTab, func() {
		if c.ShortcutRepeated() || (cs != nil && cs.isIMEComposing()) {
			return
		}
		a.cycleSessionTab(-1)
	})
	tabMod := ui.Ctrl
	if runtime.GOOS == "darwin" {
		tabMod = ui.Super
	}
	digitKeys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, key := range digitKeys {
		tabIdx := i
		c.OnWindowShortcut(tabMod, key, func() {
			if c.ShortcutRepeated() || (cs != nil && cs.isIMEComposing()) {
				return
			}
			if len(a.activeSessionList()) <= 1 {
				return
			}
			if tabIdx == 8 {
				list := a.activeSessionList()
				if len(list) > 0 {
					a.activateSessionTab(list[len(list)-1].id)
				}
				return
			}
			a.selectSessionTabByIndex(tabIdx)
		})
	}
}

func (cs *controllerSession) tryHandleTabNavigationKeyEvent(ev ui.InputEvent) bool {
	if cs == nil || cs.app == nil || ev.Kind != ui.InputKeyDown || cs.isIMEComposing() {
		return false
	}
	if len(cs.app.activeSessionList()) <= 1 {
		return false
	}
	if ev.Key == ui.KeyTab && ev.Mods == ui.Ctrl {
		cs.suppressShortcutCode(resolveInputKeyCode(ev))
		cs.releaseHeldKeys()
		cs.app.cycleSessionTab(1)
		return true
	}
	if ev.Key == ui.KeyTab && ev.Mods == (ui.Ctrl|ui.Shift) {
		cs.suppressShortcutCode(resolveInputKeyCode(ev))
		cs.releaseHeldKeys()
		cs.app.cycleSessionTab(-1)
		return true
	}
	tabMod := ui.Ctrl
	if runtime.GOOS == "darwin" {
		tabMod = ui.Super
	}
	if ev.Mods == tabMod && ev.Key >= ui.Key1 && ev.Key <= ui.Key9 {
		idx := int(ev.Key - ui.Key1)
		list := cs.app.activeSessionList()
		if idx == 8 && len(list) > 0 {
			idx = len(list) - 1
		}
		if idx < len(list) {
			cs.suppressShortcutCode(resolveInputKeyCode(ev))
			cs.releaseHeldKeys()
			cs.app.selectSessionTabByIndex(idx)
			return true
		}
	}
	return false
}

// sessionStartParams captures all options needed to launch a session in a new
// or replacement tab without touching global app-level dial state.
type sessionStartParams struct {
	attempt         int
	targetID        string
	targetOverride  *client.Device
	pinOverride     string
	initialStatus   string
	unattended      bool
	sessionKind     string
	replaceTabID    string
	forceGuestMode  bool
	guestLocalID    string
	guestClient     *client.Client
	forceRelayState bool
}

func logTabEvent(cs *controllerSession, msg string) {
	if cs != nil {
		log.Printf("session %s (%s): %s", cs.id, cs.targetName, msg)
	}
}
