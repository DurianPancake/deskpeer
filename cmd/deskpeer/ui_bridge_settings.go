package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	uin4 "syngnat.top/deskpeer/cmd/deskpeer/ui_n4"
	"syngnat.top/deskpeer/cmd/deskpeer/uibridge"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/netlink"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/winlock"
)

func (a *app) buildN4SettingsState() uibridge.SettingsState {
	linkInfo := a.localLinkSnapshot()
	detectedLinkMbps := netlink.ClampLinkMbps(linkInfo.SpeedMbps)
	maxMbps := a.effectiveMaxBitrateMbps()
	midMbps := a.effectiveAutoBitrateMbps()
	curMbps := a.settingsBitrateMbps
	if !a.bitrateSliderDirty {
		curMbps = a.effectiveBitrateForPref(a.accountPrefs.BitrateCapMbps)
	} else {
		curMbps = clampInt(curMbps, desktopBitrateMinMbps, maxMbps)
	}
	linkLbl := trf("Link %s", netlink.FormatSpeed(detectedLinkMbps))
	if strings.TrimSpace(linkInfo.Interface) != "" {
		linkLbl += " · " + linkInfo.Interface
	}

	autoStatus, autoErr := a.autostartSnapshot()
	autoOn := autoErr == nil && strings.TrimSpace(autoStatus) != ""
	autoHint := tr("Start DeskPeer automatically when signing into your desktop.")
	if autoOn {
		autoHint = autoStatus
	} else if autoErr != nil {
		autoHint = readableError(autoErr)
	}

	prefs := a.shortcutPrefs()
	crossIdx := 0
	switch prefs.CrossOSKeyMap {
	case crossOSKeyMapOn:
		crossIdx = 1
	case crossOSKeyMapOff:
		crossIdx = 2
	}
	scRows := make([]uibridge.ShortcutRowState, 0, len(shortcutSpecs))
	for _, spec := range shortcutSpecs {
		bound := prefs.Binding(spec.ID)
		scRows = append(scRows, uibridge.ShortcutRowState{
			ID:          spec.ID,
			Label:       tr(spec.Title),
			Description: tr(spec.Description),
			BindingText: formatShortcutDisplay(bound, runtime.GOOS),
			Recording:   a.recordingShortcutID == spec.ID,
			Custom:      bound != spec.DefaultCombo,
		})
	}

	closeIdx := 0
	if !a.closeToTray {
		closeIdx = 1
	}

	var macPerms []uibridge.MacPermissionItem
	if runtime.GOOS == "darwin" {
		screenOK := macScreenStatus(a.macPermissions) == permission.StatusGranted
		inputOK := macInputStatus(a.macPermissions) == permission.StatusGranted
		macPerms = []uibridge.MacPermissionItem{
			{Key: "screen", Title: tr("Screen Recording"), Detail: tr("Required to share this Mac's display during incoming sessions."), Granted: screenOK},
			{Key: "accessibility", Title: tr("Accessibility"), Detail: tr("Required to inject remote mouse and keyboard events on this Mac."), Granted: inputOK},
		}
	}

	preferredTURN, turnItems, _, turnProbing := a.buildBridgeTURNNodes()

	return uibridge.SettingsState{
		Category:         normalizeSettingsCategory(a.settingsCategory),
		ShowMacPermsPage: a.showMacPermissions,
		IsDarwin:         currentSettingsOS() == "darwin",
		IsWindows:        currentSettingsOS() == "windows",
		Fingerprint:      a.localFingerprintShort(),

		CodecIdx:          a.settingsCodecIdx,
		CodecLabel:        strings.ToUpper(codecNameForIdx(a.settingsCodecIdx)),
		BitrateMbps:       curMbps,
		MinBitrateMbps:    desktopBitrateMinMbps,
		MaxBitrateMbps:    maxMbps,
		MidBitrateMbps:    midMbps,
		LinkSpeedLabel:    linkLbl,
		SharpText444:      a.localPrefs.SharpText444,
		AllowClipboard:    a.preConnectChannels.Clipboard,
		AllowFileTransfer: a.preConnectChannels.FileTransfer,
		AllowAudio:        a.preConnectChannels.Audio,
		AllowInput:        a.preConnectChannels.Input,

		ShortcutsEnabled:    prefs.IsEnabled(),
		CrossOSMappingMode:  crossIdx,
		RecordingShortcutID: a.recordingShortcutID,
		ShortcutError:       a.shortcutEditErr,
		Shortcuts:           scRows,

		ServerURLInput:    a.serverURLInput,
		DefaultTurn:       a.accountPrefs.DefaultTurn,
		PreferredTURNNode: preferredTURN,
		TURNNodes:         turnItems,
		TURNProbeBusy:     turnProbing,
		CustomICE:         a.buildBridgeCustomICEState(),
		UpdateProxy:       a.buildBridgeUpdateProxyState(),
		CloseBehavior:     closeIdx,
		ReleaseChannel:    a.releaseChannel,

		UnattendedEnabled:       a.localUnattendedEnabled,
		UnattendedAllowExternal: a.localUnattendedAllowExternal,
		UnattendedPINInput:      a.settingsPassword,
		ShowUnattendedPIN:       a.showSettingsPassword,
		AutoLockOnDisconnect:    a.accountPrefs.AutoLockOnDisconnect,
		PrivacyCurtainSupported: privacyCurtainSupported(),
		PrivacyCurtainNeedsVDD:  privacyCurtainNeedsVDD(),
		PrivacyCurtainUsesVDD:   privacyCurtainUsesVDD(),
		PrivacyCurtainDefault:   a.hostPrivacyCurtain && privacyCurtainSupported(),
		AutostartEnabled:        autoOn,
		AutostartStatusText:     autoHint,
		WinServiceInstalled:     a.winServiceStatus == winlock.ServiceRunning || a.winServiceStatus == winlock.ServiceStopped,
		WinServiceRunning:       a.winServiceStatus == winlock.ServiceRunning,
		WinServiceBusy:          a.winServiceBusy,
		WinVDDSupportedOS:       a.winVDDStatus.SupportedOS,
		WinVDDInstalled:         a.winVDDStatus.Installed,
		WinVDDBundled:           a.winVDDStatus.Bundled,
		WinVDDBusy:              a.winVDDBusy,
		HostAutoUnlock:          a.hostAutoUnlock,
		UnlockCredConfigured:    a.unlockCredConfigured,
		UnlockPasswordInput:     a.unlockPassword,
		ShowUnlockPassword:      a.showUnlockPassword,
		UnlockCredError:         a.unlockCredErr,
		SettingsStatus:          a.settingsStatus,
		SettingsError:           a.settingsErr,
		HostShells:              a.buildBridgeHostShellOptions(),
		HostDefaultShell:        a.hostDefaultShell,
		AgentCLI:                a.buildBridgeAgentCLISettingsState(),

		MacPermsBusy:   a.macPermissionsBusy,
		MacPermsError:  a.macPermissionsErr,
		MacLaunchHost:  a.macLaunchHost,
		MacPermissions: macPerms,
	}
}

func (a *app) buildN4SettingsActions() uibridge.SettingsActions {
	return uibridge.SettingsActions{
		SelectCategory: func(cat int) {
			a.settingsCategory = normalizeSettingsCategory(cat)
			a.recordingShortcutID = ""
			a.shortcutEditErr = ""
			if a.settingsCategory == 3 {
				a.refreshTURNNodesAsync(false)
				a.loadCustomICEAsync(false)
			} else if a.settingsCategory == 4 {
				a.loadAgentCLISettings()
				a.refreshHostShellOptions()
				a.detectAgentCLIsAsync(false)
			}
		},
		SetShowMacPermsPage: func(show bool) {
			a.showMacPermissions = show
			if show {
				// macOS grants these permissions to the responsible process, so
				// the page measures again instead of trusting a cached report
				// that may describe another process, or an older state.
				a.checkMacPermissions(false)
			}
		},
		SetCodecIdx: func(idx int) {
			a.settingsCodecIdx = idx
			codecName := codecNameForIdx(idx)
			a.persistSettingsChange(func(next *client.AccountPreferences) {
				next.DefaultCodec = codecName
			})
		},
		ChangeBitrate: func(v int) {
			a.settingsBitrateMbps = v
			a.bitrateSliderDirty = true
		},
		CommitBitrate: func(v int) {
			clamped := clampInt(v, desktopBitrateMinMbps, a.effectiveMaxBitrateMbps())
			a.settingsBitrateMbps = clamped
			a.bitrateSliderDirty = false
			a.persistSettingsChange(func(next *client.AccountPreferences) {
				next.BitrateCapMbps = clamped
			})
		},
		RefreshLinkSpeed: a.refreshLocalLinkSpeedAsync,
		SetSharpText444: func(on bool) {
			a.localPrefs.SharpText444 = on
			_ = saveLocalPrefs(a.localPrefs)
			for _, s := range a.activeSessionList() {
				if s != nil && !s.isNonDesktopMode() && s.sharpText444 != on {
					s.sharpText444 = on
					go s.sendVideoSettings()
				}
			}
		},
		SetDefaultChannel: func(key string, on bool) {
			switch key {
			case "clipboard":
				a.preConnectChannels.Clipboard = on
				a.persistSettingsChange(func(next *client.AccountPreferences) { next.DefaultAllowClipboard = on })
			case "files":
				a.preConnectChannels.FileTransfer = on
				a.persistSettingsChange(func(next *client.AccountPreferences) { next.DefaultAllowFiles = on })
			case "audio":
				a.preConnectChannels.Audio = on
			case "input":
				a.preConnectChannels.Input = on
			}
		},
		SetShortcutsEnabled: a.setShortcutsEnabled,
		SetCrossOSMapping: func(idx int) {
			mode := crossOSKeyMapAuto
			if idx == 1 {
				mode = crossOSKeyMapOn
			} else if idx == 2 {
				mode = crossOSKeyMapOff
			}
			a.setCrossOSKeyMap(mode)
		},
		StartRecordShortcut: func(id string) {
			a.recordingShortcutID = id
			a.shortcutEditErr = ""
		},
		CancelRecordShortcut: func() {
			a.recordingShortcutID = ""
		},
		ResetShortcut: func(id string) {
			for _, spec := range shortcutSpecs {
				if spec.ID == id {
					a.setShortcutBinding(id, spec.DefaultCombo)
					return
				}
			}
		},
		ResetAllShortcuts: a.resetShortcutsToDefault,
		SetServerURLInput: func(v string) { a.serverURLInput = v },
		ApplyServerURL: func() {
			a.applyServerURL(a.serverURLInput)
		},
		ResetDefaultServerURL: func() {
			a.serverURLInput = defaultServerURL
			a.applyServerURL(defaultServerURL)
		},
		SetDefaultTurn: func(on bool) {
			if on {
				a.transportMode = 1
			} else {
				a.transportMode = 0
			}
			a.persistSettingsChange(func(next *client.AccountPreferences) {
				next.DefaultTurn = on
			})
		},
		SelectTURNNode: func(host string) {
			a.setPreferredTURNNode(host, false)
		},
		RefreshTURNNodes: func() {
			a.refreshTURNNodesAsync(true)
		},
		CustomICE: a.buildBridgeCustomICEActions(),
		UpdateProxy: a.buildBridgeUpdateProxyActions(),
		SetCloseBehavior: func(idx int) {
			a.setCloseBehavior(idx)
		},
		SetUnattendedPINInput: func(v string) { a.settingsPassword = v },
		SetShowUnattendedPIN:  func(v bool) { a.showSettingsPassword = v },
		SaveUnattendedPIN:     a.saveUnattendedPassword,
		DisableUnattended:     a.disableUnattended,
		SetUnattendedExternal: a.setUnattendedAllowExternal,
		SetAutoLockOnDisconnect: func(on bool) {
			a.syncHostAutoLockPolicy(on)
			a.persistSettingsChange(func(next *client.AccountPreferences) {
				next.AutoLockOnDisconnect = on
			})
		},
		SetPrivacyCurtainDefault: a.setPersistentHostPrivacyCurtain,
		ToggleAutostart:          a.toggleOSAutostart,
		InstallWinService:      a.enableWindowsService,
		UninstallWinService:    a.uninstallWindowsService,
		InstallWinVDD:          a.installWindowsVDD,
		UninstallWinVDD:        a.uninstallWindowsVDD,
		SetHostAutoUnlock:      a.setPersistentHostAutoUnlock,
		SetUnlockPasswordInput: func(v string) { a.unlockPassword = v },
		SetShowUnlockPassword:  func(v bool) { a.showUnlockPassword = v },
		SaveUnlockCredential:   a.saveWindowsUnlockCredential,
		ClearUnlockCredential:  a.clearWindowsUnlockCredential,
		CopyFingerprint: func() {
			_ = clipboard.New().Write(clipboard.KindText, []byte(a.localFingerprintShort()))
			a.showToast(tr("Node fingerprint copied"), badgeSuccess)
		},
		RefreshMacPermissions: func() { a.checkMacPermissions(false) },
		OpenMacPermissionSettings: func(key string) {
			a.checkMacPermissions(true)
			_ = key
		},
		SetHostDefaultShell: a.setPersistentHostDefaultShell,
		AgentCLI:            a.buildBridgeAgentCLISettingsActions(),
	}
}

func (a *app) buildN4HostState() uibridge.HostState {
	caller := a.hostSession.ControllerName
	if caller == "" {
		caller = approvalShortID(a.hostSession.ControllerID)
	}
	if a.hostApprovalOpen && a.hostApproval.ControllerName != "" {
		caller = a.hostApproval.ControllerName
	}
	expSec := 0
	if a.hostApprovalOpen && a.hostApproval.ExpiresAt > 0 {
		expSec = max(0, int(a.hostApproval.ExpiresAt-time.Now().Unix()))
	}
	perms := a.hostApprovalPermissions
	approvalAgent := a.hostApproval.IsAgentCLI()
	approvalShell := a.hostApproval.IsShell()
	approvalFiles := a.hostApproval.IsFiles()
	activeAgent := a.hostSession.IsAgentCLI()
	activeShell := a.hostSession.IsShell()
	activeFiles := a.hostSession.IsFiles()
	approvalNonDesktop := approvalAgent || approvalShell || approvalFiles
	activeNonDesktop := activeAgent || activeShell || activeFiles
	var approvalPerms []uibridge.HostPermissionToggle
	if !approvalNonDesktop {
		approvalPerms = []uibridge.HostPermissionToggle{
			{Key: "screen", Label: tr("View screen"), Enabled: true, Locked: true},
			{Key: "input", Label: tr("Mouse & keyboard"), Enabled: perms.Mouse || perms.Keyboard},
			{Key: "clipboard", Label: tr("Clipboard sync"), Enabled: perms.Clipboard},
			{Key: "files", Label: tr("File transfer"), Enabled: perms.Files},
			{Key: "audio", Label: tr("System audio"), Enabled: perms.AudioSystem},
			{Key: "mic", Label: tr("Microphone"), Enabled: perms.AudioMic},
		}
	}
	return uibridge.HostState{
		Active:              a.hostSessionActive,
		IsAgentCLI:          activeAgent,
		IsShell:             activeShell,
		IsFiles:             activeFiles,
		ControllerName:      caller,
		ControllerOS:        a.hostApproval.ControllerOS,
		ControllerEmail:     a.hostApproval.ControllerEmail,
		SessionID:           a.hostSession.SessionID,
		ElapsedLabel:        hostSessionElapsed(a.hostSession),
		TransportLabel:      hostSessionTransport(a.hostSession.Transport),
		RTTMs:               a.hostSession.RTTMs,
		Paused:              a.hostSession.Paused,
		Disconnecting:       a.hostSessionDisconnecting,
		DisconnectLabel:     a.hostSessionDisconnectLabel(),
		ShieldExpanded:      !activeNonDesktop && a.hostShieldExpanded,
		OverlayHidden:       a.hostSessionOverlayHiddenID != "" && a.hostSessionOverlayHiddenID == a.hostSession.SessionID,
		PrivacyCurtain:      a.hostSession.PrivacyCurtain,
		PrivacySupported:    privacyCurtainSupported(),
		LocalInputPriority:  a.hostSession.LocalInputPriority,
		ApprovalOpen:        a.hostApprovalOpen,
		ApprovalIsAgentCLI:  approvalAgent,
		ApprovalIsShell:     approvalShell,
		ApprovalIsFiles:     approvalFiles,
		ApprovalSubmitting:  a.hostApprovalSubmitting,
		ApprovalError:       a.hostApprovalError,
		ApprovalExpiresSec:  expSec,
		ApprovalTrustDevice: !approvalNonDesktop && a.hostApprovalTrust,
		ApprovalPerms:       approvalPerms,
	}
}

func (a *app) buildN4HostActions() uibridge.HostActions {
	return uibridge.HostActions{
		TogglePause: func() { a.toggleHostInputPause(!a.hostSession.Paused) },
		SendFile:    a.chooseHostFileToSend,
		ToggleShieldExpand: func() {
			a.toggleHostShieldExpanded()
		},
		RestoreOverlay:      a.restoreHostSessionOverlay,
		TogglePrivacy:       a.toggleHostPrivacyCurtain,
		ToggleLocalPriority: a.toggleHostLocalPriority,
		Disconnect:          a.disconnectHostSession,
		ToggleApprovalPerm: func(key string, on bool) {
			if a.hostApproval.IsAgentCLI() || a.hostApproval.IsShell() || a.hostApproval.IsFiles() {
				return
			}
			switch key {
			case "input":
				a.hostApprovalPermissions.Mouse = on
				a.hostApprovalPermissions.Keyboard = on
			case "clipboard":
				a.hostApprovalPermissions.Clipboard = on
			case "files":
				a.hostApprovalPermissions.Files = on
			case "audio":
				a.hostApprovalPermissions.AudioSystem = on
			case "mic":
				a.hostApprovalPermissions.AudioMic = on
			}
		},
		SetApprovalTrust: func(v bool) {
			if a.hostApproval.IsAgentCLI() || a.hostApproval.IsShell() || a.hostApproval.IsFiles() {
				a.hostApprovalTrust = false
				return
			}
			a.hostApprovalTrust = v
		},
		ApproveFull: func() { a.decideHostApproval(true) },
		ApproveViewOnly: func() {
			if a.hostApproval.IsAgentCLI() || a.hostApproval.IsShell() || a.hostApproval.IsFiles() {
				return
			}
			viewOnly := protocol.Permissions{Screen: true}
			a.decideHostApprovalWith(true, viewOnly, false)
		},
		RejectApproval: func() { a.decideHostApproval(false) },
	}
}

func (a *app) buildN4UpdateState() uibridge.UpdateState {
	phase := uibridge.UpdatePhaseUpToDate
	switch a.updates.phase {
	case updateChecking:
		phase = uibridge.UpdatePhaseChecking
	case updateAvailable:
		phase = uibridge.UpdatePhaseAvailable
	case updateDownloading, updateInstalling:
		phase = uibridge.UpdatePhaseDownloading
	case updateReady:
		phase = uibridge.UpdatePhaseReady
	case updateError:
		phase = uibridge.UpdatePhaseError
	case updateDisabled:
		phase = uibridge.UpdatePhaseDisabled
	}
	notes := ""
	var items []uibridge.ReleaseNoteItem
	techNotes := ""
	avail := a.availableUpdateVersion
	if a.updates.release != nil {
		parsed := parseReleaseNotes(a.updates.release.Notes, appLocale())
		notes = parsed.PlainText
		items = parsed.Items
		techNotes = parsed.TechnicalNotes
		if avail == "" {
			avail = a.updates.release.Version
		}
	}
	progDetail := ""
	if a.updates.phase == updateInstalling {
		progDetail = tr("Installing update…")
	} else if a.updates.total > 0 {
		progDetail = fmt.Sprintf("%.1f MB / %.1f MB", float64(a.updates.downloaded)/(1024*1024), float64(a.updates.total)/(1024*1024))
		if a.updates.speed > 0 {
			progDetail += " · " + updateRate(a.updates.speed)
			if remaining := updateRemaining(a.updates.downloaded, a.updates.total, a.updates.speed); remaining != "" {
				progDetail += " · " + remaining
			}
		}
	}
	errText := a.updates.errorText
	var errTitle, errSummary, errDetail string
	var errSteps []string
	var errCanResume bool
	if a.updates.phase == updateError {
		guide := classifyUpdateError(a.updates.errorText, a.updates.release != nil)
		errTitle = guide.Title
		errSummary = guide.Summary
		errSteps = guide.Steps
		errDetail = guide.TechnicalDetail
		errCanResume = guide.CanResume
		errText = guide.Summary
	}
	return uibridge.UpdateState{
		Open:             a.updates.open && !a.hostApprovalOpen,
		HasUpdate:        a.hasUpdateBadge(),
		Phase:            phase,
		CurrentVersion:   currentVersion(),
		AvailableVersion:      avail,
		ReleaseNotes:          notes,
		ReleaseItems:          items,
		ReleaseTechnicalNotes: techNotes,
		ShowTechnicalNotes:    a.updates.showTechnicalNotes,
		Progress:              a.updateProgress(),
		ProgressDetail:   progDetail,
		ErrorText:        errText,
		ErrorTitle:       errTitle,
		ErrorSummary:     errSummary,
		ErrorSteps:       errSteps,
		ErrorDetail:      errDetail,
		ErrorCanResume:   errCanResume,
		DisabledReason:   disabledUpdateMessage(currentInstallIssue()),
		Channel:          a.releaseChannel,
	}
}

func (a *app) buildN4UpdateActions() uibridge.UpdateActions {
	return uibridge.UpdateActions{
		Open:            a.openUpdateDrawer,
		Close:           func() { a.updates.open = false },
		CheckNow:        func() { a.checkForUpdates(true) },
		Download:        a.downloadUpdate,
		Retry:           a.retryUpdate,
		Cancel:          a.cancelUpdateDownload,
		Install:         a.restartForUpdate,
		OpenURL:              a.openUpdateReleasesPage,
		CopyErrorDetail:      a.copyUpdateErrorDetail,
		ToggleTechnicalNotes: func() { a.updates.showTechnicalNotes = !a.updates.showTechnicalNotes },
	}
}

func (a *app) buildN4MacInstallState() uibridge.MacInstallState {
	return uibridge.MacInstallState{
		Open:   a.macInstallPromptOpen,
		Busy:   a.macInstallBusy,
		Detail: disabledUpdateMessage(currentInstallIssue()),
		Error:  strings.TrimSpace(a.macInstallError),
	}
}

func (a *app) buildN4MacInstallActions() uibridge.MacInstallActions {
	return uibridge.MacInstallActions{
		Close:   func() { a.macInstallPromptOpen = false },
		Install: a.moveMacAppToApplications,
	}
}

func (a *app) renderN4HostOverlay(c *ui.Context) {
	st := a.buildN4HostState()
	act := a.buildN4BridgeActions()
	uin4.RenderHostOverlay(c, st, a.resolveDarkMode(c), c.Preferences().HighContrast, c.Preferences().ReduceMotion, act)
}
