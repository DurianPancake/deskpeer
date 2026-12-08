package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"syngnat.top/deskpeer/cmd/deskpeer/ui_n4/gallery"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/crashlog"
	"syngnat.top/deskpeer/internal/guestcode"
	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/identity"
	_ "syngnat.top/deskpeer/internal/locales"
	"syngnat.top/deskpeer/internal/natmap"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/netlink"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/sessionstore"
	"syngnat.top/deskpeer/internal/unattended"
	"syngnat.top/deskpeer/internal/vdd"
	"syngnat.top/deskpeer/internal/winlock"
)

const defaultServerURL = "https://43.139.148.5"

type app struct {
	clientMu             sync.RWMutex
	client               *client.Client
	refreshMu            sync.Mutex
	siblingSessionLoader func() (sessionstore.Session, bool)
	identityMu           sync.Mutex
	identity             *identity.Identity
	verifiedDeviceUserID string

	user     client.User
	devices  []client.Device
	selected string

	copiedDeviceID string
	copyStatus     string
	copySeq        uint64

	unattendedConnect      bool
	unattendedPassword     string
	showUnattendedPassword bool
	sessionAuthErr         string

	settingsPassword             string
	showSettingsPassword         bool
	settingsErr                  string
	settingsStatus               string
	localUnattendedEnabled       bool
	localUnattendedAllowExternal bool

	appearance       int
	languageIdx      int
	activeNav        int
	deviceQuery      string
	deviceSortByName bool
	expandedDeviceID   string
	connectMode             int
	connectSessionKind      int // 0=desktop, 1=agent, 2=shell, 3=files (Devices / Workbench)
	quickConnectSessionKind int // 0=desktop, 1=agent, 2=shell, 3=files (Remote Code / Guest dial)
	pendingShellID          string
	transportMode           int
	closeBehavior        int
	closeToTray          bool
	closeBehaviorChosen  bool
	closePromptOpen      bool
	mainWinHidden        atomic.Bool
	quitting             atomic.Bool
	shutdownOnce         sync.Once
	tray                 trayController
	quitAppFn            func()
	updateFn             func(func())
	hideToTrayFn         func()
	destroyHostOverlayFn func()
	showHostOverlayFn    func()

	email           string
	password        string
	confirmPassword string
	authMode        int
	showPassword    bool
	busy                 bool
	pendingDeviceRefresh bool
	err                  string
	status          string

	localAgent localAgentState
	managed    managedAgentState

	guestMode                bool
	guestLocalID             string
	guestClient              *client.Client
	guestTarget              client.Device
	guestCodeInput           string
	guestCodeSelection       textInputSelection
	guestUnattendedPIN       string
	showGuestUnattendedPIN   bool
	guestSessionPIN          string
	guestJoinAllowUnattended bool
	guestConnectSeq          uint64
	guestShare               guestcode.State
	guestCodeCopied          string
	guestCodeCopySeq         uint64
	fixedCodeCopied          string
	fixedCodeCopySeq         uint64
	hostSession                hostsession.State
	hostSessionActive          bool
	hostSessionDisconnecting   bool
	hostSessionOverlayHiddenID string
	hostSessionWin             *mygo.Window
	hostSessionNote            *mygo.Notification
	hostOverlayExpanded        bool
	hostOverlayVisible         bool
	hostOverlayResizing        bool
	hostFilePickerOpen         bool
	hostDockAnchor             hostOverlayAnchor
	hostDockAnchorSet          bool
	lastNotifiedHostFileID     string
	hostApproval             hostsession.ApprovalState
	hostApprovalOpen         bool
	hostApprovalSubmitting   bool
	hostApprovalError        string
	hostApprovalPermissions  protocol.Permissions
	hostApprovalTrust        bool

	// 12T Theme, Account Sync & Workbench State
	localPrefs             LocalUIPrefs
	accountPrefs           client.AccountPreferences
	availablePresets       []client.ThemePresetDescriptor
	accountSyncMu          sync.Mutex
	signalMux              *accountSignalMux
	prefsSaveMu            sync.Mutex
	prefsSaveSeq           uint64
	signalRTTMs            int
	signalEdgePOP          string
	signalOnline           bool
	signalingPinged        atomic.Bool
	lastSignalPingAt       atomic.Int64
	turnNodesMu            sync.RWMutex
	customICE              *customICEState
	updateProxy            *updateProxyUIState
	agentCLI               *agentCLISettingsState
	turnNodes              []client.TURNNode
	turnProbes             map[string]client.TURNProbeResult
	turnProbedAt           time.Time
	turnProbeBusy          bool
	turnActiveHost         string
	serverURLInput         string
	releaseChannel         string
	autostartMu            sync.RWMutex
	autostartLoaded        bool
	autostartStatus        string
	autostartErr           error
	guestPolicyLoaded      bool
	guestPolicy            guestcode.SharePolicy
	confirmDeleteDeviceID  string
	fleetScroll            ui.ScrollState
	hoveredDeviceID        string
	fleetGroupFilter       string
	fleetStatusFilter      int // 0=all, 1=online, 2=favorite
	fleetListView          bool
	fleetInspectorGroup        string
	fleetInspectorMAC          string
	fleetInspectorPolicy       string
	fleetInspectorCodec        string
	fleetInspectorEditing      string
	fleetInspectorSyncedID     string
	fleetInspectorSyncedGroup  string
	fleetInspectorSyncedMAC    string
	fleetInspectorSyncedPolicy string
	fleetInspectorSyncedCodec  string
	fleetInspectorSaving       bool
	searchFocusRequested   bool
	inlineDialInput        string
	inlineDialSelection    textInputSelection
	pinPopoverOpen         bool
	preConnectChannels     DefaultDataChannels
	selectedMonitorIdx     int
	quickConnectMode       int // 0=manual approval, 1=unattended PIN
	quickPermissionMode    int // 0=full, 1=view, 2=files
	qrAuthStart            client.QRAuthStart
	qrAuthBusy             bool
	qrAuthErr              string
	qrAuthPollingCancel    context.CancelFunc
	showMacPermissions     bool
	settingsCategory       int
	settingsCodecIdx       int
	settingsBitrateMbps    int
	recordingShortcutID    string
	shortcutEditErr        string
	localLinkMu            sync.RWMutex
	localLink              netlink.LinkInfo
	localLinkLoaded        bool
	bitrateSliderDirty     bool
	hostShieldExpanded     bool
	hostPrivacyCurtain     bool
	hostAutoUnlock         bool
	hostDefaultShell       string
	hostShells             []protocol.ShellProfile
	unlockPassword         string
	showUnlockPassword     bool
	unlockCredConfigured   bool
	unlockCredErr          string
	winServiceStatus       winlock.ServiceStatus
	winServiceBusy         bool
	winServiceReconciling  atomic.Bool
	winServiceSyncOpMu     sync.Mutex
	winServiceSyncMu       sync.Mutex
	winServiceSyncErr      string
	winServiceAuthExpired  bool
	devicesLoaded          bool
	hostHealthSince        time.Time
	hostHealthGuideOpen    bool
	hostHealthDismissedFor localHostHealthReason
	hostHealthBusy         bool
	winVDDStatus           vdd.Status
	winVDDBusy             bool
	macInstallPromptOpen   bool
	macInstallBusy         bool
	macInstallError        string
	toastText              string
	toastTone              badgeTone
	toastSeq               uint64

	win                    *mygo.Window
	startMu                sync.Mutex
	startSeq               uint64
	startCancel            context.CancelFunc
	session                *controllerSession
	sessions               []*controllerSession
	activeSessionID        string
	tabsVersion            atomic.Uint64
	sessionWinFocused      atomic.Bool
	sessionClosePromptOpen bool
	fullscreenChromeHidden bool
	fullscreenChromePeek   bool
	tabStripScroll         ui.ScrollState
	peerCapsMu             sync.RWMutex
	peerCaps               map[string][]string
	winKeyHookMu           sync.Mutex
	appWinKeyHook          *winKeyHook
	sessionWin             atomic.Pointer[mygo.Window]
	devicePreviews         map[string]devicePreviewState
	updates                updateState
	availableUpdateVersion string
	macPermissions         permission.Report
	macPermissionsErr      string
	macPermissionsBusy     bool
	macPermissionsLoaded   bool
	macPermissionProbeAt   time.Time
	macLaunchHost          string
}

func main() {
	captureCheck := len(os.Args) > 1 && os.Args[1] == "capture-check"
	if cleanupCrashLog, err := crashlog.Install(crashlog.DefaultPath("DESKPEER_CRASH_LOG_PATH", "deskpeer-crash.log")); err == nil {
		defer cleanupCrashLog()
	} else {
		log.Printf("install crash log: %v", err)
	}
	mygo.App.SetLanguages("en", "zh-Hans")

	baseURL := effectiveServerURL(os.Getenv("DESKPEER_URL"))

	app := &app{
		client: client.New(baseURL),
		status: "Not signed in",
		preConnectChannels: DefaultDataChannels{
			Clipboard:    true,
			FileTransfer: true,
			Audio:        true,
			Input:        true,
		},
		localLink:           netlink.LinkInfo{SpeedMbps: netlink.DefaultFallbackLinkMbps},
		settingsBitrateMbps: desktopBitrateAutoMbps,
	}
	app.initLocalUIPrefs(strings.TrimSpace(os.Getenv("DESKPEER_URL")))
	if strings.Contains(filepath.ToSlash(os.Args[0]), "/DeskPeer Dev.app/") {
		appIsDev = func() bool { return true }
	}
	app.macLaunchHost = macTerminalLaunchHost(
		macBundleIdentifier(),
		os.Getenv("__CFBundleIdentifier"),
		os.Getenv("TERM_PROGRAM"),
	)
	if shouldRelaunchMacAppFromFinder(
		app.macLaunchHost,
		appIsDev(),
		macLaunchServicesRelaunchRequested(),
		os.Getenv("DESKPEER_MAC_RELAUNCH"),
	) {
		_ = os.Remove(permission.StatusPath())
		if relaunched, err := relaunchMacAppFromFinder(); err != nil {
			log.Printf("relaunch through LaunchServices failed: %v", err)
		} else if relaunched {
			log.Printf("relaunched through LaunchServices to detach macOS permissions from %s", app.macLaunchHost)
			return
		}
	}
	if !captureCheck {
		if !mygo.App.RequestSingleInstanceLock() {
			return
		}
		mygo.App.OnSecondInstance(func(_ []string, _ string) {
			if app.quitting.Load() {
				return
			}
			app.showMainWindow()
		})
	}
	if id, err := loadIdentity(); err == nil {
		app.identity = id
	} else {
		log.Printf("load identity: %v", err)
	}

	app.loadLocalUnattended()
	app.loadLocalHostPolicy()
	app.loadAgentCLISettings()
	app.refreshLocalAgentState()

	defer app.shutdown()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { app.quitting.Store(true) })
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		app.shutdown()
	})

	mygo.App.WhenReady(func() {
		if captureCheck {
			if err := runCaptureCheck(); err != nil {
				log.Print(err)
				os.Exit(1)
			}
			os.Exit(0)
		}
		if strings.TrimSpace(os.Getenv("DESKPEER_UI_GALLERY")) == "1" {
			gal := gallery.NewState()
			app.win = mygo.NewWindow(mygo.WindowOptions{
				Title:           "DeskPeer — N4 UI Gallery",
				TitleBarStyle:   mygo.TitleBarHidden,
				TitleBarHeight:  42,
				BackgroundColor: "light-dark(#EAECF0, #16181D)",
				Width:           1280,
				Height:          800,
				MinWidth:        980,
				MinHeight:       640,
				Content:         ui.View(gal.Render),
			})
			return
		}
		app.loadAppearancePreference()
		setLanguageByIndex(app.languageIdx)
		app.loadClosePreference()
		app.win = mygo.NewWindow(mygo.WindowOptions{
			Title:                "DeskPeer",
			StateKey:             "deskpeer-main",
			TitleBarStyle:        mygo.TitleBarHidden,
			TitleBarHeight:       42,
			TrafficLightPosition: &mygo.Point{X: 14, Y: 14},
			Vibrancy:             mygo.VibrancyNone,
			BackgroundColor:      "light-dark(#F6F2F9, #141117)",
			Width:                1280,
			Height:               800,
			MinWidth:             980,
			MinHeight:            640,
			Content:              ui.View(app.view),
		})
		app.win.OnClose(app.handleWindowClose)
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if app.quitting.Load() {
				return
			}
			if !hasVisibleWindows || (app.win != nil && app.win.IsMinimized()) {
				app.showMainWindow()
			}
		})
		app.startUpdateChecks()
		app.startHealthMonitor()
		app.refreshLocalLinkSpeedAsync()
		go natmap.Default().WarmUp(context.Background())
		if stunURLs := natprobe.DefaultWarmUpSTUNURLs(app.apiClient().BaseURL()); len(stunURLs) > 0 {
			go natprobe.Default().WarmUp(context.Background(), stunURLs)
		}
		go app.watchGuestShare()
		go app.watchHostSession()
		go app.watchHostApproval()
		if !app.restoreSession() {
			app.startManagedAgent()
		}
		app.loadMacPermissionReport()
		if runtime.GOOS == "darwin" && !app.macPermissionsLoaded {
			// No report measured under this app's TCC identity: probe once now
			// instead of leaving the sidebar and the permissions page empty.
			app.checkMacPermissions(false)
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *app) view(c *ui.Context) {
	primaryMod := ui.Ctrl
	if runtime.GOOS == "darwin" {
		primaryMod = ui.Super
	}
	c.OnWindowShortcut(primaryMod, ui.KeyK, func() {
		a.searchFocusRequested = true
		if a.activeNav != navWorkspace && a.activeNav != navFleet {
			a.selectNav(navFleet)
		}
	})
	if a.isN4Active() {
		a.renderN4View(c)
		return
	}
	useMica := c.Vibrancy() && !c.Preferences().ReduceTransparency
	if useMica {
		c.Root().Background(ui.Transparent)
	}
	p := a.resolvePalette(c, useMica)
	themed := ui.Themed(c, p.uiTheme(c.Preferences())).Fill()
	if useMica {
		themed.Background(ui.Transparent)
	}
	themed.Children(func() {
		if a.user.ID == "" {
			a.guestView(c, p)
		} else {
			a.devicesView(c, p)
		}
		a.hostApprovalModal(c, p)
		a.closeBehaviorPromptModal(c, p)
		a.hostHealthGuideModal(c, p)
		a.macInstallPromptModal(c, p)
		a.updateDrawerView(c, p)
		a.toastOverlay(c, p)
	})
}

func (a *app) signIn() {
	if a.busy {
		return
	}
	email := strings.TrimSpace(a.email)
	if email == "" {
		a.err = tr("Enter your email address.")
		return
	}
	if a.password == "" {
		a.err = tr("Enter your password.")
		return
	}

	password := a.password
	a.busy = true
	a.err = ""
	a.status = "Signing in…"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		user, err := a.client.Login(ctx, email, password)
		if err != nil {
			a.update(func() {
				a.busy = false
				a.err = readableError(err)
				a.status = "Not signed in"
			})
			return
		}
		a.finishInteractiveAuth(ctx, user)
	}()
}

func (a *app) signUp() {
	if a.busy {
		return
	}
	email := strings.TrimSpace(a.email)
	if email == "" {
		a.err = tr("Enter your email address.")
		return
	}
	if a.password == "" {
		a.err = tr("Enter your password.")
		return
	}
	if msg := validateRegistrationPassword(a.password); msg != "" {
		a.err = msg
		return
	}
	if a.confirmPassword == "" {
		a.err = tr("Enter your password again.")
		return
	}
	if a.password != a.confirmPassword {
		a.err = tr("Passwords do not match.")
		return
	}

	password := a.password
	a.busy = true
	a.err = ""
	a.status = "Creating account…"
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		user, err := a.client.Register(ctx, email, password)
		if err != nil {
			a.update(func() {
				a.busy = false
				a.err = readableError(err)
				a.status = "Not signed in"
			})
			return
		}
		a.finishInteractiveAuth(ctx, user)
	}()
}

// validateRegistrationPassword checks new-account password constraints while
// leaving login unconstrained for existing accounts.
func validateRegistrationPassword(password string) string {
	if strings.ContainsFunc(password, unicode.IsSpace) {
		return tr("Password cannot contain spaces.")
	}
	if utf8.RuneCountInString(password) < 6 {
		return tr("Password must be at least 6 characters.")
	}
	return ""
}

func (a *app) finishAuth(ctx context.Context, user client.User) {
	a.finishAuthWithOptions(ctx, user, false)
}

func (a *app) finishInteractiveAuth(ctx context.Context, user client.User) {
	a.finishAuthWithOptions(ctx, user, true)
}

func (a *app) finishAuthWithOptions(ctx context.Context, user client.User, forceServiceSync bool) {
	a.stopManagedAgentAndWait()
	a.persistSessionWithForce(forceServiceSync)
	c := a.apiClient()
	devices, err := c.ListDevices(ctx)
	controllerID := a.currentIdentityDeviceID()
	if err == nil {
		var registerErr error
		controllerID, registerErr = a.ensureLocalDeviceForUser(ctx, user.ID, devices)
		if registerErr != nil {
			log.Printf("register controller device: %v", registerErr)
		}
		if refreshed, listErr := c.ListDevices(ctx); listErr == nil {
			devices = refreshed
		}
	}
	localState := loadLocalAgentState(user.Email)
	visible := visibleDevicesFor(devices, controllerID, localState.DeviceID)
	a.update(func() {
		a.busy = false
		a.user = user
		a.localAgent = mergeLocalAgentState(a.localAgent, localState)
		a.password = ""
		a.confirmPassword = ""
		a.authMode = authModeSignIn
		a.devices = devices
		a.devicesLoaded = err == nil
		a.hostHealthSince = hostHealthNowFn()
		a.hostHealthDismissedFor = ""
		a.hostHealthGuideOpen = false
		a.devicePreviews = nil
		a.selected = a.preferredDeviceID(visible)
		a.ensureNonLocalSelection()
		a.activeNav = navWorkspace
		a.clearGuestState()
		a.guestClient = nil
		a.guestUnattendedPIN = ""
		a.showGuestUnattendedPIN = false
		if err != nil {
			a.err = readableError(err)
			a.status = "Signed in; could not load devices"
		} else {
			a.err = ""
			a.status = fmt.Sprintf(tr("Signed in as %s"), user.Email)
		}
		a.startManagedAgentWithReplaceMode("force")
		a.startAccountSync()
		go a.syncAccountPreferences(user.ID)
		a.flushPendingDeviceRefresh()
	})
	a.refreshLocalHostHealthAsync()
	a.preloadDevicePreviews(user.Email, visible)
}

func (a *app) requestDeviceRefresh() {
	if a.user.ID == "" {
		return
	}
	if a.busy {
		a.pendingDeviceRefresh = true
		return
	}
	a.refreshDevices()
}

func (a *app) flushPendingDeviceRefresh() {
	if !a.pendingDeviceRefresh || a.busy || a.user.ID == "" {
		return
	}
	a.pendingDeviceRefresh = false
	a.refreshDevices()
}

func (a *app) refreshDevices() {
	if a.busy || a.user.ID == "" {
		return
	}
	email := a.user.Email
	userID := a.user.ID
	a.busy = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		devices, err := a.client.ListDevices(ctx)
		if err != nil && sessionInvalid(err) {
			if refreshErr := a.refreshAccessToken(ctx); refreshErr == nil {
				devices, err = a.client.ListDevices(ctx)
			}
		}
		controllerID := a.currentIdentityDeviceID()
		if err == nil && controllerID == "" {
			if registeredID, regErr := a.ensureLocalDeviceForUser(ctx, userID, devices); regErr == nil {
				controllerID = registeredID
			}
		}
		localState := loadLocalAgentState(email)
		visible := visibleDevicesFor(devices, controllerID, localState.DeviceID)
		a.update(func() {
			a.busy = false
			if err != nil {
				a.err = readableError(err)
				a.flushPendingDeviceRefresh()
				return
			}
			a.localAgent = mergeLocalAgentState(a.localAgent, localState)
			a.devices = devices
			a.devicesLoaded = true
			a.preloadDevicePreviews(email, visible)
			a.ensureNonLocalSelection()
			a.err = ""
			a.refreshTURNNodesAsync(false)
			a.loadCustomICEAsync(false)
			a.flushPendingDeviceRefresh()
		})
	}()
}

func (a *app) deleteDevice(id string) {
	id = strings.TrimSpace(id)
	if id == "" || a.busy || a.user.ID == "" {
		return
	}
	email := a.user.Email
	deleteIDs := a.collectDuplicateMobileDeviceIDs(id)
	a.busy = true
	a.status = tr("Removing device…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		for i, targetID := range deleteIDs {
			delErr := a.client.DeleteDevice(ctx, targetID)
			if delErr != nil && sessionInvalid(delErr) {
				if refreshErr := a.refreshAccessToken(ctx); refreshErr == nil {
					delErr = a.client.DeleteDevice(ctx, targetID)
				}
			}
			if i == 0 && delErr != nil {
				err = delErr
				break
			}
		}
		var devices []client.Device
		if err == nil {
			devices, _ = a.client.ListDevices(ctx)
		}
		localState := loadLocalAgentState(email)
		a.update(func() {
			a.busy = false
			if err != nil {
				a.err = readableError(err)
				a.flushPendingDeviceRefresh()
				return
			}
			a.localAgent = mergeLocalAgentState(a.localAgent, localState)
			if devices != nil {
				a.devices = devices
			} else {
				removed := make(map[string]struct{}, len(deleteIDs))
				for _, rid := range deleteIDs {
					removed[rid] = struct{}{}
				}
				filtered := a.devices[:0]
				for _, d := range a.devices {
					if _, drop := removed[d.ID]; !drop {
						filtered = append(filtered, d)
					}
				}
				a.devices = filtered
			}
			a.ensureNonLocalSelection()
			a.err = ""
			a.status = tr("Device removed")
			a.flushPendingDeviceRefresh()
		})
	}()
}

func (a *app) signOut() {
	a.cancelQRPolling()
	c := a.apiClient()
	access, refresh, _ := c.Session()
	svcSess, svcErr := sessionstore.LoadSession(serviceSessionPathFn())
	hasSvcSess := svcErr == nil && (svcSess.AccessToken != "" || svcSess.RefreshToken != "")
	c.SetTokens("", "")
	a.clearLocalDeviceIdentity()
	go func(api *client.Client, desktopAccess, desktopRefresh string, svc sessionstore.Session, revokeSvc bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = api.RevokeSessionTokens(ctx, desktopAccess, desktopRefresh)
		if revokeSvc && (svc.RefreshToken != desktopRefresh || svc.AccessToken != desktopAccess) {
			_ = api.RevokeSessionTokens(ctx, svc.AccessToken, svc.RefreshToken)
		}
	}(c, access, refresh, svcSess, hasSvcSess)
	a.user = client.User{}
	a.closeAllSessions()
	a.stopAccountSync()
	a.stopManagedAgent()
	a.clearSession()
	_ = sessionstore.Clear(serviceSessionPathFn())
	_ = winlock.ClearServiceAuthStatus(serviceAuthStatusPathFn())
	a.setWinServiceSyncErr(nil)
	a.setWinServiceAuthExpired(false)
	a.clearWindowsServiceSession()
	a.pendingDeviceRefresh = false
	a.localAgent = localAgentState{}
	a.devices = nil
	a.devicesLoaded = false
	a.hostHealthSince = time.Time{}
	a.hostHealthDismissedFor = ""
	a.hostHealthGuideOpen = false
	a.devicePreviews = nil
	a.selected = ""
	a.clearGuestState()
	a.guestClient = nil
	a.guestCodeInput = ""
	a.guestCodeSelection = textInputSelection{}
	a.guestUnattendedPIN = ""
	a.showGuestUnattendedPIN = false
	a.guestShare.Code = ""
	a.guestShare.DeviceCode = ""
	a.guestShare.TargetID = ""
	a.guestCodeCopied = ""
	a.guestCodeCopySeq++
	a.fixedCodeCopied = ""
	a.fixedCodeCopySeq++
	a.copiedDeviceID = ""
	a.copyStatus = ""
	a.copySeq++
	a.deviceQuery = ""
	a.deviceSortByName = false
	a.expandedDeviceID = ""
	a.pinPopoverOpen = false
	a.fleetGroupFilter = ""
	a.fleetStatusFilter = 0
	a.fleetInspectorGroup = ""
	a.fleetInspectorMAC = ""
	a.fleetInspectorPolicy = ""
	a.fleetInspectorCodec = ""
	a.fleetInspectorEditing = ""
	a.fleetInspectorSyncedID = ""
	a.fleetInspectorSyncedGroup = ""
	a.fleetInspectorSyncedMAC = ""
	a.fleetInspectorSyncedPolicy = ""
	a.fleetInspectorSyncedCodec = ""
	a.fleetInspectorSaving = false
	a.confirmDeleteDeviceID = ""
	a.activeNav = navWorkspace
	a.connectMode = 0
	a.email = ""
	a.password = ""
	a.confirmPassword = ""
	a.authMode = authModeSignIn
	a.showPassword = false
	a.unattendedConnect = false
	a.unattendedPassword = ""
	a.showUnattendedPassword = false
	a.sessionAuthErr = ""
	a.settingsPassword = ""
	a.settingsErr = ""
	a.err = ""
	a.status = "Not signed in"
	a.startManagedAgent()
}

func (a *app) selectedDevice() (client.Device, bool) {
	return a.selectedDeviceByID(a.selected)
}

func (a *app) selectedDeviceByID(id string) (client.Device, bool) {
	if a.guestMode && a.guestTarget.ID != "" {
		return a.guestTarget, true
	}
	for _, device := range a.visibleDevices() {
		if device.ID == id {
			return device, true
		}
	}
	return client.Device{}, false
}

func (a *app) visibleDevices() []client.Device {
	return a.visibleDevicesFrom(a.devices)
}

func (a *app) visibleDevicesFrom(devices []client.Device) []client.Device {
	return visibleDevicesFor(devices, a.currentIdentityDeviceID(), a.localDeviceID())
}

func isMobilePlatform(platform string) bool {
	switch strings.ToLower(strings.TrimSpace(platform)) {
	case "android", "ios":
		return true
	default:
		return false
	}
}

func isWoLRelayDevice(d client.Device) bool {
	return strings.EqualFold(strings.TrimSpace(d.Role), "wol_relay")
}

func isRemoteControllableDevice(d client.Device) bool {
	return !strings.EqualFold(strings.TrimSpace(d.Role), "controller") && !isWoLRelayDevice(d) && !isMobilePlatform(d.Platform)
}

func stripControllerSuffix(name string) string {
	trimmed := strings.TrimSpace(name)
	const suffix = " (controller)"
	if len(trimmed) > len(suffix) && strings.EqualFold(trimmed[len(trimmed)-len(suffix):], suffix) {
		return strings.TrimSpace(trimmed[:len(trimmed)-len(suffix)])
	}
	return trimmed
}

func mobileControllerDedupKey(d client.Device) string {
	if !strings.EqualFold(strings.TrimSpace(d.Role), "controller") || !isMobilePlatform(d.Platform) {
		return ""
	}
	baseName := strings.ToLower(stripControllerSuffix(d.Name))
	if baseName == "" {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(d.Platform)) + ":" + baseName
}

func mobileControllerPreferred(cand, cur client.Device) bool {
	if cand.Online != cur.Online {
		return cand.Online
	}
	if cand.LastSeenAt != cur.LastSeenAt {
		return cand.LastSeenAt > cur.LastSeenAt
	}
	if cand.CreatedAt != cur.CreatedAt {
		return cand.CreatedAt > cur.CreatedAt
	}
	return strings.TrimSpace(cand.PublicKey) != "" && strings.TrimSpace(cur.PublicKey) == ""
}

func (a *app) collectDuplicateMobileDeviceIDs(id string) []string {
	ids := []string{id}
	var target client.Device
	found := false
	for _, d := range a.devices {
		if d.ID == id {
			target = d
			found = true
			break
		}
	}
	if !found {
		return ids
	}
	key := mobileControllerDedupKey(target)
	if key == "" {
		return ids
	}
	for _, d := range a.devices {
		if d.ID != id && mobileControllerDedupKey(d) == key {
			ids = append(ids, d.ID)
		}
	}
	return ids
}

func visibleDevicesFor(devices []client.Device, controllerID, localAgentID string) []client.Device {
	visible := make([]client.Device, 0, len(devices))
	mobileIdx := make(map[string]int)
	for _, device := range devices {
		if controllerID != "" && device.ID == controllerID && device.ID != localAgentID {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(device.Role), "controller") {
			if !isMobilePlatform(device.Platform) {
				continue
			}
			device.Name = stripControllerSuffix(device.Name)
			if key := mobileControllerDedupKey(device); key != "" {
				if idx, exists := mobileIdx[key]; exists {
					if mobileControllerPreferred(device, visible[idx]) {
						visible[idx] = device
					}
					continue
				}
				mobileIdx[key] = len(visible)
			}
		}
		visible = append(visible, device)
	}
	return visible
}

func deviceIDIn(devices []client.Device, id string) bool {
	for _, device := range devices {
		if device.ID == id {
			return true
		}
	}
	return false
}

func (a *app) localDevice() (client.Device, bool) {
	id := a.localDeviceID()
	if id != "" {
		for _, device := range a.devices {
			if device.ID == id {
				return device, true
			}
		}
	}
	for _, device := range a.devices {
		if a.isLocalDevice(device) {
			return device, true
		}
	}
	return client.Device{}, false
}

func (a *app) localFixedDeviceCode() string {
	if code := guestCodeDigits(a.guestShare.DeviceCode); len(code) == 9 {
		return code
	}
	for _, device := range a.devices {
		if a.isLocalDevice(device) {
			if code := guestCodeDigits(device.DeviceCode); len(code) == 9 {
				return code
			}
		}
	}
	return ""
}

func (a *app) copyFixedDeviceCode(code string) {
	code = guestCodeDigits(code)
	if len(code) != 9 {
		return
	}
	if err := clipboard.New().Write(clipboard.KindText, []byte(code)); err != nil {
		a.showToast(tr("Copy failed"), badgeDanger)
		return
	}
	a.fixedCodeCopySeq++
	seq := a.fixedCodeCopySeq
	a.fixedCodeCopied = code
	a.showToast(tr("Fixed device code copied"), badgeSuccess)
	go func() {
		time.Sleep(2 * time.Second)
		a.update(func() {
			if a.fixedCodeCopySeq == seq {
				a.fixedCodeCopied = ""
			}
		})
	}()
}

func (a *app) preferredDeviceID(devices []client.Device) string {
	for _, device := range devices {
		if !a.isLocalDevice(device) && isRemoteControllableDevice(device) {
			return device.ID
		}
	}
	for _, device := range devices {
		if !a.isLocalDevice(device) {
			return device.ID
		}
	}
	return firstDeviceID(devices)
}

func (a *app) copyDeviceID(id string) {
	if id == "" {
		return
	}
	a.copySeq++
	seq := a.copySeq
	a.copiedDeviceID = id
	if err := clipboard.New().Write(clipboard.KindText, []byte(id)); err != nil {
		a.copyStatus = "failed"
		a.status = tr("Copy failed")
	} else {
		a.copyStatus = "copied"
		a.status = tr("Copied")
	}
	go func() {
		time.Sleep(2 * time.Second)
		a.update(func() {
			if a.copySeq == seq {
				a.copyStatus = ""
				a.copiedDeviceID = ""
			}
		})
	}()
}

func formatTimestamp(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "—"
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if ts, err := time.Parse(layout, raw); err == nil {
			return ts.In(time.Local).Format("2006-01-02 15:04")
		}
	}
	return raw
}

func (a *app) shutdown() {
	a.quitting.Store(true)
	a.shutdownOnce.Do(func() {
		a.closeAllSessions()
		a.stopAccountSync()
		a.cancelQRPolling()
		a.stopManagedAgentAndWait()
		a.clearHostSessionUI()
		a.destroyTray()
	})
}

func (a *app) update(fn func()) {
	if a.quitting.Load() {
		return
	}
	if a.updateFn != nil {
		a.updateFn(fn)
		return
	}
	if a.win == nil {
		fn()
		return
	}
	a.win.Update(func() {
		if a.quitting.Load() {
			return
		}
		fn()
	})
}

func firstDeviceID(devices []client.Device) string {
	if len(devices) == 0 {
		return ""
	}
	return devices[0].ID
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

func currentVersion() string {
	version := strings.TrimSpace(appVersion())
	if version == "" {
		return "dev"
	}
	if appIsDev() && !strings.HasSuffix(strings.ToLower(version), "-dev") {
		return version + "-dev"
	}
	return version
}
var (
	errorURLPattern     = regexp.MustCompile(`(?i)\b(?:https?|wss?)://[^\s"']+`)
	errorDialTCPPattern = regexp.MustCompile(`(?i)\bdial tcp\s+\[?[0-9a-f.:]+\]?(?::\d+)?`)
	errorHostReplacer   = strings.NewReplacer(
		"43.139.148.5", "signaling server",
		"signal-direct.syngnat.top", "signaling server",
		"signal.syngnat.top", "signaling server",
	)
)

func sanitizeServerErrorText(msg string) string {
	redacted := errorURLPattern.ReplaceAllString(msg, "signaling server")
	redacted = errorDialTCPPattern.ReplaceAllString(redacted, "connect signaling server")
	return errorHostReplacer.Replace(redacted)
}

func readableError(err error) string {
	if err == nil {
		return ""
	}
	var httpErr *client.HTTPError
	if errors.As(err, &httpErr) {
		switch httpErr.Code {
		case "invalid_credentials":
			return tr("Invalid email or password.")
		case "unauthorized", "invalid_refresh_token":
			return tr("Session expired. Please sign in again.")
		case "email_taken":
			return tr("This email is already registered.")
		case "invalid_email":
			return tr("Enter a valid email address.")
		case "disposable_email":
			return tr("Please use a permanent email address instead of a disposable one.")
		case "weak_password":
			if strings.Contains(strings.ToLower(httpErr.Message), "space") {
				return tr("Password cannot contain spaces.")
			}
			return tr("Password must be at least 6 characters, with no spaces.")
		case "registration_disabled":
			return tr("Registration is currently disabled.")
		case "rate_limited":
			return tr("Too many attempts. Please wait before trying again.")
		case "invalid_guest_code":
			return tr("Remote code is invalid or expired.")
		case "device_not_available":
			return tr("The remote PC is not available for sharing.")
		}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return tr("Request timed out. Check your network and try again.")
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return tr("Request timed out. Check your network and try again.")
	}
	if errors.Is(err, context.Canceled) {
		return tr("Request canceled.")
	}
	var urlErr *url.Error
	var opErr *net.OpError
	if errors.As(err, &urlErr) || errors.As(err, &opErr) {
		return tr("Could not reach the signaling server. Check your network and try again.")
	}
	if msg, ok := formatIdentityOrSecurityError(err); ok {
		return msg
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, errSelfControlMsg):
		return tr(errSelfControlMsg)
	case strings.Contains(msg, "External unattended access is disabled on this device."):
		return tr("External unattended access is disabled on this device.")
	case strings.Contains(msg, "too many unattended attempts; try again later"):
		return tr("Too many unattended PIN attempts. Please wait and try again.")
	}
	return sanitizeServerErrorText(msg)
}
func (a *app) loadLocalUnattended() {
	state, err := unattended.Load(unattendedStatePath())
	if err != nil {
		a.settingsErr = readableError(err)
		a.settingsStatus = "Could not read the local unattended setting."
		return
	}
	a.localUnattendedEnabled = state.Enabled
	a.localUnattendedAllowExternal = state.ExternalAllowed()
	if state.Enabled {
		a.settingsStatus = "Unattended access is on for this PC's Agent."
	} else {
		a.settingsStatus = "Unattended access is off for this PC's Agent."
	}
}

func (a *app) setUnattendedAllowExternal(allow bool) {
	prev := a.localUnattendedAllowExternal
	a.localUnattendedAllowExternal = allow
	a.settingsErr = ""
	path := unattendedStatePath()
	go func() {
		err := unattended.SetAllowExternal(path, allow)
		a.update(func() {
			if err != nil {
				a.localUnattendedAllowExternal = prev
				a.settingsErr = readableError(err)
				a.showToast(readableError(err), badgeDanger)
				return
			}
			a.localUnattendedAllowExternal = allow
			if allow {
				a.showToast(tr("External device-code + PIN access enabled"), badgeSuccess)
			} else {
				a.showToast(tr("External device-code + PIN access disabled"), badgeNeutral)
			}
		})
	}()
}

func (a *app) saveUnattendedPassword() {
	if a.busy {
		return
	}
	pin := unattended.NormalizePIN(a.settingsPassword)
	a.settingsPassword = pin
	a.settingsErr = ""
	if pin == "" {
		a.settingsErr = trf("Enter a %d-digit PIN before enabling unattended access.", unattended.PINLength)
		return
	}
	if err := unattended.ValidatePIN(pin); err != nil {
		a.settingsErr = trf("Use exactly %d digits.", unattended.PINLength)
		return
	}
	a.busy = true
	go func() {
		err := unattended.SetPassword(unattendedStatePath(), pin)
		a.update(func() {
			a.busy = false
			if err != nil {
				a.settingsErr = readableError(err)
				a.settingsStatus = "Could not enable unattended access."
				return
			}
			a.localUnattendedEnabled = true
			a.settingsPassword = ""
			a.settingsErr = ""
			a.settingsStatus = "Unattended access is on. DeskPeer will require the PIN."
			a.status = "Unattended access enabled"
			a.showToast(tr("Unattended access enabled"), badgeSuccess)
		})
	}()
}

func (a *app) disableUnattended() {
	if a.busy {
		return
	}
	a.busy = true
	a.settingsErr = ""
	go func() {
		err := unattended.Disable(unattendedStatePath())
		a.update(func() {
			a.busy = false
			if err != nil {
				a.settingsErr = readableError(err)
				a.settingsStatus = "Could not disable unattended access."
				return
			}
			a.localUnattendedEnabled = false
			a.settingsPassword = ""
			a.settingsStatus = "Unattended access is off. DeskPeer will reject unattended requests."
			a.status = "Unattended access disabled"
			a.showToast(tr("Unattended access disabled"), badgeNeutral)
		})
	}()
}

func unattendedStatePath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_UNATTENDED_PATH")); path != "" {
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "unattended.json")
}

func loadIdentity() (*identity.Identity, error) {
	path := identityPath()
	id, recovered, err := identity.LoadOrRecover(path)
	if recovered {
		log.Printf("local controller identity was incomplete or corrupted; regenerated %s (backup saved as .corrupt)", path)
	}
	return id, err
}

func identityPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_CONTROLLER_IDENTITY_PATH")); path != "" {
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "identity.json")
}
