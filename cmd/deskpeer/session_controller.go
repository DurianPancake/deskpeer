package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/pion/webrtc/v4"

	"syngnat.top/deskpeer/internal/audio"
	"syngnat.top/deskpeer/internal/client"
	"syngnat.top/deskpeer/internal/clipboard"
	"syngnat.top/deskpeer/internal/filetransfer"
	"syngnat.top/deskpeer/internal/identity"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/protocol"
	"syngnat.top/deskpeer/internal/securemsg"
	"syngnat.top/deskpeer/internal/session"
)

type heldKey struct {
	Code uint32
	Key  string
}

type controllerSession struct {
	app             *app
	id              string
	localID         string
	targetID        string
	targetName      string
	targetPlatform  string
	targetPublicKey string
	guestMode       bool
	guestClient     *client.Client
	useSharedSignal bool
	forceRelay          bool
	p2pOnly             bool
	turnHost            string
	relayBitrateCapMbps int
	p2pRetryAttempt     int
	requestMode     string
	unattendedPIN   string
	reconnectPIN    string
	userID          string
	initialShellID  string
	connectCancel   context.CancelFunc
	connecting      atomic.Bool
	ended           atomic.Bool
	endTitle        string
	endReason       string
	endCanRetryTURN bool
	activeTab       atomic.Bool
	tabAudioOverride atomic.Int32
	bgVideoPaused   atomic.Bool
	bgPauseMu       sync.Mutex
	bgPauseTimer    *time.Timer
	peerMultiSession atomic.Bool
	peerVideoPause   atomic.Bool
	bitrateSliderDirty     bool
	bitrateSliderDraftMbps int
	retrying        atomic.Bool
	peer            *session.Peer
	channels        session.Channels
	ws              *client.SignalConn
	wsCloseOnce     sync.Once
	bitmap             *ui.Bitmap
	screen             ui.Handle
	status             string
	remoteWarningCode      protocol.ErrorCode
	remoteWarning          string
	remoteWarningUntil     time.Time
	remoteWarningBound     atomic.Bool
	hasRemoteWarningAtomic atomic.Bool
	pathLabel              string
	pathLabelBound         atomic.Bool
	pathKnownAtomic        atomic.Bool
	pathIsRelayAtomic      atomic.Bool
	startedAt          time.Time
	mu        sync.Mutex
	closed    atomic.Bool

	monitors               []protocol.MonitorInfo
	selectedMonitor        int
	resolutionPresets      []protocol.ResolutionPreset
	videoFPSIndex          int
	videoResolutionIndex   int
	videoCodecIndex        int
	fitMode                int
	fitModeAtomic          atomic.Int32
	actualPanX             float32
	actualPanY             float32
	viewportPhysW          atomic.Int32
	viewportPhysH          atomic.Int32
	painterScaleBits       atomic.Uint32
	videoDrawActive        atomic.Bool
	videoDrawLastCount     int64
	videoDrawLastActiveAt  time.Time
	videoDrawLastPanX      float32
	videoDrawLastPanY      float32
	cachedDisplayScale     float64
	cachedDisplayScaleAt   time.Time
	displayScaleFn         func() float64
	prescaleMu             sync.Mutex
	prescaleTimer          *time.Timer
	lastSnappedAspectW     int
	lastSnappedAspectH     int
	videoCodecChoices      []protocol.VideoCodec
	agentVideoCodecs       []protocol.VideoCodec
	preferredVideoCodec    protocol.VideoCodec
	activeVideoCodec       protocol.VideoCodec
	videoTracks            map[protocol.VideoCodec]*webrtc.TrackRemote
	videoReceivers         map[protocol.VideoCodec]*webrtc.RTPReceiver
	rtcpReceivers          map[*webrtc.RTPReceiver]bool
	inputReady                 bool
	pointerReady               bool
	inputReadyAtomic           atomic.Bool
	pointerReadyAtomic         atomic.Bool
	channelsBound              atomic.Bool
	inputChAtomic              atomic.Pointer[webrtc.DataChannel]
	pointerChAtomic            atomic.Pointer[webrtc.DataChannel]
	targetVideoFPSAtomic       atomic.Int32
	remoteVideoWidth           atomic.Int32
	remoteVideoHeight          atomic.Int32
	hasTransientDesktopWarning atomic.Bool
	remoteInputBlockedWarning  atomic.Bool
	videoPresent               videoPresentState
	n4Cache                    n4SessionViewCache
	toolbarCache               sessionToolbarCache
	uiStateVersion             atomic.Uint64
	remoteSystemActions    map[string]bool
	remoteVideoTrack       *webrtc.TrackRemote
	videoReceiver          *webrtc.RTPReceiver
	lastPLI                atomic.Int64
	videoTransport         string
	videoRelay             bool
	videoRelayActive       atomic.Bool
	videoChroma444Active   atomic.Bool
	measuredRTTMicros      atomic.Int64
	videoSettings          protocol.VideoSettings
	videoDecoderStarted    bool
	videoDecoderCodec      protocol.VideoCodec
	videoDecoderMode       string
	videoDecoderHardware   string
	videoDecoderTransport  string
	videoDecoderWidth      int
	videoDecoderHeight     int
	videoDecoderOutWidth   int
	videoDecoderOutHeight  int
	videoDecoderChroma444  bool
	videoDecoderCancel     context.CancelFunc
	videoDecoderGeneration uint64
	videoDecoderFailures   atomic.Int32
	videoLastFailureAt     atomic.Int64
	videoFallbackPending   atomic.Bool
	hardwareDecodeBlocked  map[protocol.VideoCodec]bool
	videoDecoderDone       chan struct{}
	videoFrames            chan *decodedVideoFrame
	videoFree              chan []byte
	videoRestartMu         sync.Mutex
	previewOwner           string
	previewMu              sync.Mutex
	lastPreviewAt          time.Time
	previewBusy            atomic.Bool
	offerSent              bool
	remoteDescriptionReady bool
	pendingRemoteICE       []webrtc.ICECandidateInit
	pendingLocalICE        []webrtc.ICECandidateInit
	localICEReady          bool
	localNATType           string
	localNATStep           int
	localNATMultiIP        bool
	peerNATType            string
	peerNATStep            int
	localHostCands         int
	localSrflxCands        int
	localIPv6Cands         int
	remoteHostCands        int
	remoteSrflxCands       int
	remoteIPv6Cands        int
	lastICEState           string
	mediaConnected         atomic.Bool
	firstFrameReady        atomic.Bool
	firstFrameOnce         sync.Once
	renderedFrameCount     atomic.Int64
	lastRenderedFrameAt    atomic.Int64
	renderedFPS            atomic.Int32
	decodedFPS             atomic.Int32
	hasMeasuredFPS         atomic.Bool
	telemetryVersion       atomic.Uint64
	showLocalCursor    bool
	sharpText444       bool
	encoderSpeed       string
	decoderMode        string
	remoteCursorHidden       bool
	remoteCursorShape        string
	remoteCursorBound        atomic.Bool
	remoteCursorHiddenAtomic atomic.Bool
	remoteCursorUIAtomic     atomic.Int32
	swapCmdCtrl        bool
	sessionWinFocused  atomic.Bool
	winKeyHook         *winKeyHook
	term               *sessionTerminalState
	agent              *sessionAgentState
	requestTimer     *time.Timer
	negotiationTimer *time.Timer
	inputMu                sync.Mutex
	textKeys               map[uint32]bool
	heldKeys               map[heldKey]bool
	suppressedShortcutKeys map[uint32]bool
	heldButtons            map[string]bool
	heldMouseButtonsCount  atomic.Int32
	imeComposing      bool
	lastComposeEnded  time.Time
	lastPhysicalKey   time.Time
	lastPhysicalUIKey ui.Key
	pendingTextKey    *pendingTextKey
	deferTextKeys     *bool
	nowFn             func() time.Time
	inputSender       func(input.Event)
	lastPointerX     float64
	lastPointerY     float64
	scrollRemX       float64
	scrollRemY       float64

	clipboardOnce        sync.Once
	clipboardMu          sync.Mutex
	clipboardHash        [32]byte
	clipboardSyncEnabled atomic.Bool
	clipboardWakeCh      chan struct{}
	clipboardBackend     clipboard.Backend
	clipboardSendFn      func([]byte) error
	controlSendFn        func(protocol.ControlMessage) error
	clipboardFileMu      sync.Mutex
	clipboardFileCancel  context.CancelFunc
	clipboardFileSeq     uint64
	filesReady          bool
	filesReadyBound     atomic.Bool
	filesReadyAtomic    atomic.Bool
	fileMu              sync.Mutex
	fileClosed          bool
	fileRx              *filetransfer.Receiver
	fileRxErr           error
	fileMgr             *sessionFileManager
	clipboardBatch      filetransfer.ClipboardBatch
	sendFilesMu         sync.Mutex
	done                chan struct{}
	doneOnce            sync.Once

	pointerMu         sync.Mutex
	pointerLoopOnce   sync.Once
	pointerNotify     chan struct{}
	pointerSeq        atomic.Uint64
	pendingPointer    bool
	pendingPointerX   float64
	pendingPointerY   float64
	hasSentPointer    bool
	lastSentPointerX  float64
	lastSentPointerY  float64
	lastPointerSent   time.Time
	dragState         dragPointerState
	inputQueue        orderedInputQueue
	pendingScroll     bool
	pendingScrollPosX float64
	pendingScrollPosY float64
	pendingScrollDX  int32
	pendingScrollDY  int32
	scrollTimer      *time.Timer
	lastScrollSentAt time.Time
	lastInputSendErr atomic.Int64

	audioSystemOn  atomic.Bool
	audioMicOn     atomic.Bool
	lastAudioErrAt atomic.Int64
	systemPlayer   audio.Player
	micPlayer     audio.Player
	permissionsMu sync.RWMutex
	permissions   protocol.Permissions

	telemetryMu      sync.Mutex
	telemetry        session.TelemetrySnapshot
	rttHistory       []float64
	bitrateMbps      float64
	prevBytes        uint64
	prevSampleAt     time.Time
	diagnosticsOpen    atomic.Bool
	lastRenderScalePct atomic.Int32
	displayPopoverOpen bool
	audioPopoverOpen   bool
	actionsPopoverOpen bool
	sessionToastText   string
	sessionToastTone   badgeTone
	sessionToastSeq    uint64
	fileTransfer       sessionFileTransferState
}

func (a *app) beginStartSession(timeout time.Duration) (uint64, context.Context, context.CancelFunc) {
	a.startMu.Lock()
	defer a.startMu.Unlock()
	if a.startCancel != nil {
		a.startCancel()
	}
	a.startSeq++
	seq := a.startSeq
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	a.startCancel = cancel
	return seq, ctx, cancel
}

func (a *app) isCurrentStart(seq uint64) bool {
	a.startMu.Lock()
	defer a.startMu.Unlock()
	return a.startSeq == seq && a.startCancel != nil
}

func (a *app) finishStartSession(seq uint64) {
	a.startMu.Lock()
	if a.startSeq == seq && a.startCancel != nil {
		a.startCancel()
		a.startCancel = nil
	}
	a.startMu.Unlock()
}

func (a *app) cancelPendingStart() bool {
	a.startMu.Lock()
	cancelled := a.startCancel != nil
	if a.startCancel != nil {
		a.startCancel()
		a.startCancel = nil
	}
	a.startSeq++
	a.startMu.Unlock()
	return cancelled
}

func (a *app) startSession() { a.startSessionWithKind(a.selectedSessionKind()) }

func (a *app) startSessionWithKind(sessionKind string) {
	a.startSessionWithAttempt(0, "", "", "", false, sessionKind)
}

func (a *app) startSessionWithAttempt(attempt int, targetIDOverride, pinOverride, initialStatusOverride string, unattendedOverride bool, sessionKindOverride string) {
	a.startSessionInTab(sessionStartParams{
		attempt:       attempt,
		targetID:      targetIDOverride,
		pinOverride:   pinOverride,
		initialStatus: initialStatusOverride,
		unattended:    unattendedOverride,
		sessionKind:   sessionKindOverride,
	})
}

func (cs *controllerSession) bindChannels() {
	cs.channels.Control.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleControl(msg.Data)
	})
	cs.channels.Control.OnOpen(func() {
		if !cs.isNonDesktopMode() {
			cs.sendAudioState()
		}
	})
	cs.channels.AudioSystem.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleAudio(audio.SourceSystem, msg.Data)
	})
	cs.channels.AudioMic.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleAudio(audio.SourceMicrophone, msg.Data)
	})
	cs.bindAtomicInputChannels()
	cs.remoteWarningBound.Store(true)
	cs.filesReadyBound.Store(true)
	cs.channels.Input.OnOpen(func() {
		cs.setInputReady(true)
		log.Printf("session %s input channel open", cs.id)
		cs.updateSessionUI(func() {})
	})
	cs.channels.Input.OnClose(func() {
		cs.setInputReady(false)
		log.Printf("session %s input channel closed", cs.id)
		cs.updateSessionUI(func() {})
	})
	if cs.channels.Pointer != nil {
		cs.channels.Pointer.OnOpen(func() {
			cs.setPointerReady(true)
		})
		cs.channels.Pointer.OnClose(func() {
			cs.setPointerReady(false)
		})
	}
	cs.channels.Clipboard.OnOpen(func() {
		if !cs.isNonDesktopMode() {
			cs.clipboardOnce.Do(func() { go cs.clipboardLoop() })
		}
	})
	cs.channels.Clipboard.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleClipboard(msg.Data)
	})
	cs.channels.Files.OnOpen(func() {
		cs.filesReadyAtomic.Store(true)
		cs.mu.Lock()
		cs.filesReady = true
		cs.mu.Unlock()
		cs.updateSessionUI(func() {})
	})
	cs.channels.Files.OnClose(func() {
		cs.filesReadyAtomic.Store(false)
		cs.handleFilesChannelClosed()
	})
	cs.channels.Files.OnMessage(func(msg webrtc.DataChannelMessage) {
		cs.handleFile(msg.Data)
	})
	cs.bindFSChannel()
	cs.bindTerminalChannel()
}

func (cs *controllerSession) audioLabel(source audio.Source) string {
	enabled := cs.audioSystemOn.Load()
	label := tr("System sound")
	if source == audio.SourceMicrophone {
		enabled = cs.audioMicOn.Load()
		label = tr("Microphone")
	}
	if enabled {
		return label + ": " + tr("on")
	}
	return label + ": " + tr("off")
}

func (cs *controllerSession) toggleAudio(source audio.Source) {
	permissions := cs.permissionSnapshot()
	if (source == audio.SourceSystem && !permissions.AudioSystem) || (source == audio.SourceMicrophone && !permissions.AudioMic) {
		return
	}
	if source == audio.SourceSystem {
		enabled := !cs.audioSystemOn.Load()
		cs.audioSystemOn.Store(enabled)
		if enabled && cs.tabAudioOverride.Load() == tabAudioModeForceMute {
			if cs.isActiveTab() {
				cs.tabAudioOverride.Store(tabAudioModeAuto)
			} else {
				cs.tabAudioOverride.Store(tabAudioModeForceOn)
			}
		}
		cs.applyEffectiveAudioMute()
		cs.sendAudioState()
	} else {
		enabled := !cs.audioMicOn.Load()
		cs.audioMicOn.Store(enabled)
		if enabled && cs.tabAudioOverride.Load() == tabAudioModeForceMute {
			if cs.isActiveTab() {
				cs.tabAudioOverride.Store(tabAudioModeAuto)
			} else {
				cs.tabAudioOverride.Store(tabAudioModeForceOn)
			}
		}
		cs.applyEffectiveAudioMute()
		cs.sendAudioState()
	}
	if cs.app != nil {
		cs.app.tabsVersion.Add(1)
	}
	cs.updateSessionUI(func() {
		cs.status = cs.audioLabel(source)
	})
}

func (cs *controllerSession) sendAudioState() {
	if cs == nil || cs.channels.Control == nil || cs.isNonDesktopMode() {
		return
	}
	system := cs.audioSystemOn.Load()
	mic := cs.audioMicOn.Load()
	_ = session.SendControl(cs.channels.Control, protocol.ControlMessage{Type: protocol.ControlAudioSystem, Enabled: &system})
	_ = session.SendControl(cs.channels.Control, protocol.ControlMessage{Type: protocol.ControlAudioMic, Enabled: &mic})
}

func (cs *controllerSession) handleAudio(source audio.Source, data []byte) {
	enabled := cs.audioSystemOn.Load()
	player := cs.systemPlayer
	if source == audio.SourceMicrophone {
		enabled = cs.audioMicOn.Load()
		player = cs.micPlayer
	}
	if !enabled || !cs.effectiveAudioAudible() || player == nil {
		return
	}
	pcm, err := audio.DecodePacket(data)
	if err != nil {
		return
	}
	if err := player.Write(pcm); err != nil {
		now := time.Now().Unix()
		prev := cs.lastAudioErrAt.Load()
		if now-prev >= 5 && cs.lastAudioErrAt.CompareAndSwap(prev, now) {
			msg := err.Error()
			cs.updateSessionUI(func() {
				cs.status = tr("Audio playback: ") + msg
			})
		}
	}
}
func (cs *controllerSession) chooseAndSendFile() {
	if cs == nil || !cs.filesAvailable() || !cs.permissionSnapshot().Files {
		if cs != nil {
			cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
		}
		return
	}
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: cs.app.sessionWin.Load(), Title: tr("Send a file to the remote device")})
		if err != nil {
			log.Printf("session %s file picker failed: %v", cs.id, err)
			msg := err.Error()
			cs.updateFileTransfer("send", "", tr("File transfer"), tr("File picker: ")+msg, 0, 0, false, badgeDanger, 0)
			cs.updateSessionUI(func() { cs.status = tr("File picker: ") + msg })
			return
		}
		if len(paths) == 0 {
			return
		}
		path := paths[0]
		fileName := filepath.Base(path)
		cs.updateFileTransfer("send", "", fileName, tr("Preparing file…"), 0, -1, true, badgeAccent, 0)

		cs.sendFilesMu.Lock()
		defer cs.sendFilesMu.Unlock()
		manifest, err := filetransfer.SendFile(cs.done, path, cs.channels.Files.Send, cs.channels.Files.BufferedAmount, func(event filetransfer.Event) {
			if cs.isFileTransferCompleted(event.Manifest.ID) {
				return
			}
			isStart := event.Type == "start"
			if isStart || cs.shouldEmitFileTransferProgressUI(event.Sent, event.Total, false) {
				detail := formatTransferProgress(event.Sent, event.Total)
				cs.updateFileTransfer("send", event.Manifest.ID, event.Manifest.Name, detail, event.Sent, event.Total, true, badgeAccent, 0)
				cs.updateSessionUI(func() {
					cs.status = fmt.Sprintf(tr("Sending %s: %d/%d"), event.Manifest.Name, event.Sent, event.Total)
				})
			}
		})
		if err != nil {
			log.Printf("session %s file send failed (%s): %v", cs.id, path, err)
			errMsg := err.Error()
			cs.updateFileTransfer("send", manifest.ID, fileName, localizeFileTransferError(err), 0, 0, false, badgeDanger, 0)
			cs.updateSessionUI(func() {
				cs.status = tr("File send failed: ") + errMsg
			})
			return
		}
		log.Printf("session %s file frames sent (%s, %d bytes)", cs.id, manifest.Name, manifest.Size)
		if !cs.isFileTransferCompleted(manifest.ID) {
			seq := cs.updateFileTransfer("send", manifest.ID, manifest.Name, tr("Waiting for remote device to save…"), manifest.Size, manifest.Size, true, badgeAccent, 0)
			time.AfterFunc(4*time.Second, func() {
				if cs.closed.Load() || cs.isFileTransferCompleted(manifest.ID) {
					return
				}
				snap := cs.fileTransferSnapshot()
				if snap.visible && snap.seq == seq && snap.tone != badgeDanger {
					cs.markFileTransferCompleted("send", manifest.ID, manifest.Name, "", manifest.Size)
				}
			})
		}
		cs.updateSessionUI(func() {
			cs.status = tr("Sent") + " " + manifest.Name
		})
	}()
}

func (cs *controllerSession) filesAvailable() bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.filesReady && cs.channels.Files != nil && !cs.closed.Load()
}

func (cs *controllerSession) handleFile(data []byte) {
	if !cs.permissionSnapshot().Files {
		return
	}
	receiver := cs.fileReceiver()
	if receiver == nil {
		return
	}
	event, err := receiver.Handle(data)
	if err != nil {
		if errors.Is(err, filetransfer.ErrFileRejectedOrCanceled) {
			return
		}
		if errors.Is(err, filetransfer.ErrClipboardFilesDisabled) {
			log.Printf("session %s ignoring clipboard file transfer (disabled)", cs.id)
			return
		}
		log.Printf("session %s file receive failed: %v", cs.id, err)
		if strings.TrimSpace(event.Manifest.TransferID) != "" {
			cs.failFileTask(event.Manifest.TransferID, err.Error())
		}
		_ = cs.sendControlMsg(protocol.ControlMessage{Type: protocol.ControlError, Code: protocol.ErrorCodeFileTransfer, Message: "File receive failed: " + err.Error()})
		cs.updateFileTransfer("receive", "", tr("File transfer"), err.Error(), 0, 0, false, badgeDanger, 0)
		cs.updateSessionUI(func() {
			cs.status = tr("File receive failed: ") + err.Error()
		})
		return
	}
	switch event.Type {
	case "start", "progress":
		trackedInQueue := cs.updateDownloadTaskFromEvent(event)
		isStart := event.Type == "start"
		if event.Manifest.Purpose != filetransfer.PurposeClipboard && (!trackedInQueue || !cs.isFileManagerOpen()) {
			if isStart || cs.shouldEmitFileTransferProgressUI(event.Sent, event.Total, false) {
				cs.updateFileTransfer("receive", event.Manifest.ID, event.Manifest.Name, formatTransferProgress(event.Sent, event.Total), event.Sent, event.Total, true, badgeAccent, 0)
				if !trackedInQueue {
					cs.updateSessionUI(func() {
						cs.status = fmt.Sprintf(tr("Receiving %s: %d/%d"), event.Manifest.Name, event.Sent, event.Total)
					})
				}
			}
		}
	case "complete":
		if event.Manifest.Purpose == filetransfer.PurposeClipboard {
			if !cs.permissionSnapshot().ClipboardFiles {
				return
			}
			if paths, ready := cs.clipboardBatch.Add(event); ready {
				cs.setClipboardFiles(paths)
			}
			return
		}
		_ = cs.sendControlMsg(protocol.ControlMessage{
			Type: protocol.ControlFileProgress, FileID: event.Manifest.ID, FileName: event.Manifest.Name, FilePath: event.Path, FileDone: true, Sent: event.Sent, Total: event.Total,
		})
		log.Printf("session %s file received (%s -> %s)", cs.id, event.Manifest.Name, event.Path)
		trackedInQueue := cs.updateDownloadTaskFromEvent(event)
		if !trackedInQueue || !cs.isFileManagerOpen() {
			cs.markFileTransferCompleted("receive", event.Manifest.ID, event.Manifest.Name, event.Path, event.Total)
		}
		if !trackedInQueue {
			cs.updateSessionUI(func() {
				cs.status = tr("File received: ") + event.Path
			})
		}
	case "cancel":
		cs.updateDownloadTaskFromEvent(event)
	}
}

func (cs *controllerSession) fileReceiver() *filetransfer.Receiver {
	cs.fileMu.Lock()
	defer cs.fileMu.Unlock()
	if cs.fileClosed {
		return nil
	}
	if cs.fileRx == nil && cs.fileRxErr == nil {
		cs.fileRx, cs.fileRxErr = filetransfer.NewReceiver(sessionDownloadDir())
		if cs.fileRx != nil {
			cs.fileRx.SetDestResolver(cs.resolveControllerDownloadDir)
		}
		if cs.fileRxErr != nil {
			errText := cs.fileRxErr.Error()
			cs.updateSessionUI(func() {
				cs.status = tr("File receive failed: ") + errText
			})
		}
	}
	return cs.fileRx
}

func sessionDownloadDir() string {
	if dir := strings.TrimSpace(os.Getenv("DESKPEER_DOWNLOAD_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", "DeskPeer")
	}
	return filepath.Join(home, "Downloads", "DeskPeer")
}

func (cs *controllerSession) closeDone() {
	cs.doneOnce.Do(func() {
		if cs.done != nil {
			close(cs.done)
		}
	})
}

func (cs *controllerSession) handleControl(data []byte) {
	message, err := session.DecodeControl(data)
	if err != nil {
		return
	}
	switch message.Type {
	case protocol.ControlPermissions:
		if message.Permissions != nil && !cs.isNonDesktopMode() {
			cs.setPermissions(*message.Permissions)
		}
		cs.setRemoteSystemActions(message.SystemActions)
		cs.updateSessionUI(func() {})
	case protocol.ControlMonitors:
		cs.updateSessionUI(func() {
			cs.monitors = message.Monitors
			selected, requestSelect := resolveSessionMonitor(cs.monitors, cs.selectedMonitor, message.MonitorID)
			cs.selectedMonitor = selected
			if requestSelect {
				_ = session.SendControl(cs.channels.Control, protocol.ControlMessage{Type: protocol.ControlSelectMonitor, MonitorID: selected})
			}
			if monitor, ok := cs.selectedMonitorInfo(); ok {
				cs.applyMonitorDefaults(monitor)
				cs.sendVideoSettings()
				if settings, ok := cs.currentVideoSettings(); ok {
					cs.status = fmt.Sprintf(tr("%d fps · %dx%d"), settings.FPS, settings.Width, settings.Height)
				}
			}
		})
	case protocol.ControlVideoStatus:
		cs.mu.Lock()
		oldTransport := cs.videoTransport
		oldCodec := cs.activeVideoCodec
		oldWidth, oldHeight := cs.videoSettings.Width, cs.videoSettings.Height
		cs.videoTransport = message.Transport
		cs.videoRelay = message.Relay
		cs.videoRelayActive.Store(message.Relay)
		cs.videoChroma444Active.Store(message.Video != nil && message.Video.ChromaSubsampling == protocol.ChromaSubsampling444)
		cs.activeVideoCodec = message.Codec
		if cs.activeVideoCodec == protocol.VideoCodecAuto {
			if message.Video != nil {
				cs.activeVideoCodec = protocol.NormalizeVideoCodec(message.Video.Codec)
			}
		}
		if cs.activeVideoCodec == protocol.VideoCodecAuto {
			cs.activeVideoCodec = protocol.VideoCodecFromTransport(message.Transport)
		}
		if message.Video != nil {
			cs.videoSettings = *message.Video
			if message.Video.Width > 0 && message.Video.Height > 0 {
				cs.remoteVideoWidth.Store(int32(message.Video.Width))
				cs.remoteVideoHeight.Store(int32(message.Video.Height))
			}
			if message.Video.FPS > 0 {
				cs.targetVideoFPSAtomic.Store(int32(message.Video.FPS))
			}
		}
		prevRemoteCursorHidden := cs.remoteCursorHidden
		nextRemoteCursorHidden := message.Video != nil && message.Video.HideRemoteCursor
		cs.remoteCursorHidden = nextRemoteCursorHidden
		if !nextRemoteCursorHidden {
			cs.remoteCursorShape = ""
			cs.remoteCursorUIAtomic.Store(int32(ui.CursorDefault))
		} else {
			cs.remoteCursorUIAtomic.Store(int32(mapRemoteCursorShape(cs.remoteCursorShape)))
		}
		cs.remoteCursorHiddenAtomic.Store(nextRemoteCursorHidden)
		cs.remoteCursorBound.Store(true)
		codecsChanged := false
		if len(message.Codecs) > 0 {
			negotiated := protocol.VideoCodecNegotiationOrder(desktopVideoCodecs(), message.Codecs)
			if len(negotiated) > 0 {
				nextChoices := append([]protocol.VideoCodec{protocol.VideoCodecAuto}, negotiated...)
				if !slices.Equal(cs.videoCodecChoices, nextChoices) {
					cs.videoCodecChoices = nextChoices
					codecsChanged = true
					if cs.videoCodecIndex < 0 || cs.videoCodecIndex >= len(cs.videoCodecChoices) {
						cs.videoCodecIndex = 0
					}
				}
			}
		}
		newWidth, newHeight := cs.videoSettings.Width, cs.videoSettings.Height
		activeCodec := cs.activeVideoCodec
		cs.mu.Unlock()
		if activeCodec != protocol.VideoCodecAuto {
			cs.videoFallbackPending.Store(false)
			if oldTransport != message.Transport || oldCodec != activeCodec || oldWidth != newWidth || oldHeight != newHeight {
				cs.videoDecoderFailures.Store(0)
			}
			go cs.syncVideoDecoder()
		} else {
			cs.videoFallbackPending.Store(false)
			cs.videoDecoderFailures.Store(0)
			go cs.stopVideoDecoder()
			cs.setVideoStatus(tr("Remote RTP video is unavailable."))
		}
		if message.Video != nil || codecsChanged || prevRemoteCursorHidden != nextRemoteCursorHidden {
			cs.updateSessionUI(func() {
				if oldCodec != "" && oldCodec != protocol.VideoCodecAuto && oldCodec != activeCodec {
					cs.adoptActiveVideoCodec(activeCodec)
				} else if codecsChanged {
					cs.reconcileVideoCodecIndex(activeCodec)
				}
				if message.Video != nil && activeCodec != protocol.VideoCodecAuto {
					cs.status = fmt.Sprintf("%s stream: %d fps · %dx%d", strings.ToUpper(string(activeCodec)), message.Video.FPS, message.Video.Width, message.Video.Height)
				}
			})
		}
	case protocol.ControlCursor:
		cs.mu.Lock()
		prevShape := cs.remoteCursorShape
		hidden := cs.remoteCursorHidden
		if prevShape != message.Cursor {
			cs.remoteCursorShape = message.Cursor
		}
		cs.mu.Unlock()
		nextUI := mapRemoteCursorShape(message.Cursor)
		prevUI := mapRemoteCursorShape(prevShape)
		cs.remoteCursorUIAtomic.Store(int32(nextUI))
		cs.remoteCursorBound.Store(true)
		if hidden && !cs.showLocalCursor && prevUI != nextUI {
			cs.requestCursorRedraw()
		}
	case protocol.ControlError:
		warnCode := message.Code
		if isTransientDesktopUnavailableError(message.Code, message.Message) {
			warnCode = protocol.ErrorCodeDesktopUnavailable
		} else if isFatalRemoteVideoError(message.Code, message.Message) {
			cs.videoFallbackPending.Store(true)
			go cs.stopVideoDecoder()
		}
		localized := localizeRemoteError(warnCode, message.Message)
		if localized == "" {
			localized = tr("The remote device reported an error.")
		}
		if warnCode == protocol.ErrorCodeFileTransfer {
			cs.failActiveFileTransfer(localized)
			cs.failActiveFileManagerTasks(localized)
		}
		ttl := 15 * time.Second
		if warnCode == protocol.ErrorCodeDesktopUnavailable {
			ttl = 0
		}
		cs.setRemoteWarning(warnCode, localized, ttl)
		cs.updateSessionUI(func() {
			if !cs.firstFrameReady.Load() && warnCode != protocol.ErrorCodeDesktopUnavailable {
				cs.status = tr("Remote error: ") + localized
			}
		})
	case protocol.ControlTerminalMode:
		cs.handleTerminalModeControl(message)
	case protocol.ControlAgentMode:
		cs.handleAgentModeControl(message)
	case protocol.ControlFilesMode:
		if message.Enabled == nil || *message.Enabled {
			cs.enableFilesMode()
			cs.updateSessionUI(func() {})
		}
	case protocol.ControlFileProgress:
		if !cs.isFileManagerOpen() {
			if message.FileDone || (message.Total > 0 && message.Sent >= message.Total) {
				cs.markFileTransferCompleted("send", message.FileID, message.FileName, message.FilePath, message.Total)
			} else if message.Total > 0 && !cs.isFileTransferCompleted(message.FileID) && cs.shouldEmitFileTransferProgressUI(message.Sent, message.Total, false) {
				cs.updateFileTransfer("send", message.FileID, message.FileName, formatTransferProgress(message.Sent, message.Total), message.Sent, message.Total, true, badgeAccent, 0)
			}
			cs.updateSessionUI(func() {
				if message.Total > 0 {
					cs.status = fmt.Sprintf(tr("File %s: %d/%d"), message.FileName, message.Sent, message.Total)
				}
			})
		}
	}
}

func envFlag(name string) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	return value == "1" || value == "true" || value == "yes" || value == "on"
}
func (a *app) failSession(err error) {
	a.update(func() {
		a.busy = false
		a.status = "Session failed"
		a.err = readableError(err)
		if a.session == nil {
			if window := a.sessionWin.Swap(nil); window != nil {
				runAfterLeavingFullscreen(window, window.Destroy)
			}
		}
		if a.user.ID != "" && a.session == nil {
			a.startAccountSync()
		}
	})
}

func (a *app) currentIdentityDeviceID() string {
	a.identityMu.Lock()
	defer a.identityMu.Unlock()
	if a.identity == nil {
		return ""
	}
	return a.identity.DeviceID
}

func (a *app) clearLocalDeviceIdentity() {
	a.identityMu.Lock()
	defer a.identityMu.Unlock()
	a.verifiedDeviceUserID = ""
	if a.identity != nil {
		a.identity.DeviceID = ""
		if a.identity.Validate() == nil {
			_ = a.identity.Save(identityPath())
		}
	}
}

func (a *app) ensureLocalDevice(ctx context.Context) (string, error) {
	return a.ensureLocalDeviceWith(ctx, a.guestMode, a.guestLocalID, a.user.ID)
}

func (a *app) ensureLocalDeviceWith(ctx context.Context, guestMode bool, guestLocalID, userID string) (string, error) {
	if guestMode && guestLocalID != "" {
		return guestLocalID, nil
	}
	a.identityMu.Lock()
	id := a.identity
	verified := id != nil && id.DeviceID != "" && userID != "" && a.verifiedDeviceUserID == userID
	a.identityMu.Unlock()
	if verified {
		return id.DeviceID, nil
	}
	devices, err := a.client.ListDevices(ctx)
	if err != nil {
		return "", err
	}
	return a.ensureLocalDeviceForUser(ctx, userID, devices)
}

func (a *app) ensureLocalDeviceForUser(ctx context.Context, userID string, devices []client.Device) (string, error) {
	a.identityMu.Lock()
	if a.identity == nil || a.identity.Validate() != nil {
		id, err := loadIdentity()
		if err != nil {
			a.identityMu.Unlock()
			return "", err
		}
		a.identity = id
	}
	id := a.identity
	if id.DeviceID != "" && userID != "" && a.verifiedDeviceUserID == userID {
		deviceID := id.DeviceID
		a.identityMu.Unlock()
		return deviceID, nil
	}
	existingID := id.DeviceID
	publicKey, keyErr := id.PublicBundle()
	a.identityMu.Unlock()
	if keyErr != nil {
		return "", keyErr
	}
	if existingID != "" {
		for _, device := range devices {
			if device.ID == existingID {
				a.identityMu.Lock()
				if userID != "" {
					a.verifiedDeviceUserID = userID
				}
				a.identityMu.Unlock()
				return device.ID, nil
			}
		}
	}
	hostname := "DeskPeer Controller"
	if name, err := osHostname(); err == nil && name != "" {
		hostname = name + " (controller)"
	}
	device, err := a.client.CreateDevice(ctx, hostname, runtime.GOOS, publicKey, "controller")
	if err != nil {
		return "", err
	}
	a.identityMu.Lock()
	a.identity.DeviceID = device.ID
	if userID != "" {
		a.verifiedDeviceUserID = userID
	}
	saveErr := a.identity.Save(identityPath())
	a.identityMu.Unlock()
	if saveErr != nil {
		return "", saveErr
	}
	return device.ID, nil
}

func (a *app) sessionView(c *ui.Context) {
	if a.isN4Active() {
		a.renderN4SessionView(c)
		return
	}
	cs := a.session
	if cs != nil {
		cs.commitPendingVideoFrame()
	}
	stageStatus := buildSessionStageStatus(cs, a.status, a.err)
	// Follow the active light/dark appearance for tabs, toolbar, popovers, diagnostics,
	// file transfer, and Agent CLI; only the remote desktop video canvas backdrop stays dark.
	p := a.resolvePalette(c, false)
	isFS := sessionWindowFullscreen(a, cs)
	chromeHidden, chromePeek := a.fullscreenChromeEffectiveState(cs, stageStatus.Visible, isFS)
	ui.Themed(c, p.uiTheme(c.Preferences())).Fill().Children(func() {
		a.registerSessionWindowShortcuts(c, cs)
		ui.Column(c).Fill().Background(p.WindowBG).Children(func() {
			if !chromeHidden {
				a.render12TSessionTabBar(c, p)
				a.renderSessionTopBar(c, p, cs, stageStatus)
				ui.Box(c).Height(1).WidthPercent(100).Shrink(0).Background(p.Border)
				if cs != nil && !cs.ended.Load() && !stageStatus.Visible {
					if _, warning := cs.activeRemoteWarning(); warning != "" {
						ui.Row(c).WidthPercent(100).Shrink(0).Padding(7, 12).Gap(8).AlignItems(ui.Center).Background(p.WarningSoft).Children(func() {
							ui.Icon(c, alertSVG).Size(15, 15).TextColor(p.Warning)
							ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
								ui.Text(c, warning).FontSize(11.5).LineHeight(1.35).TextColor(p.Warning)
							})
							sessionToolButton(c, p, "Dismiss", false, false, false, cs.dismissRemoteWarning).Height(24)
						})
						ui.Box(c).Height(1).WidthPercent(100).Shrink(0).Background(p.WarningBorder)
					}
				}
			}
			stageKey := "12t-stage-empty"
			if cs != nil {
				stageKey = "12t-stage-" + cs.id
			}
			videoBackdrop := cs == nil || (!cs.isAgentMode() && !cs.isFileManagerOpen() && !cs.isHeadlessMode() && !cs.isShellMode())
			stageCanvasBG := p.WindowBG
			if videoBackdrop {
				stageCanvasBG = p.StageBG
			}
			ui.Row(c).WidthPercent(100).Grow(1).Shrink(1).Basis(0).MinHeight(0).Children(func() {
				ui.Box(c).Key(stageKey).Grow(1).HeightPercent(100).MinWidth(0).Background(stageCanvasBG).Children(func() {
					if cs != nil && cs.ended.Load() {
						a.render12TTabEndOverlay(c, p, cs)
					} else {
						if cs != nil && cs.renderLegacyNonVideoStage(c, p) {
						} else if cs != nil && cs.bitmap != nil {
							cs.renderVideoStageImage(c, !stageStatus.Visible && !a.sessionClosePromptOpen)
						}
						renderSessionStageOverlay(c, p, stageStatus, a.closeSession, a.reconnectSessionViaTURN)
					}
				})
				if cs != nil && !cs.ended.Load() && !cs.isNonDesktopMode() {
					cs.diagnosticsDrawer(c, p)
				}
			})
		})
		if chromeHidden {
			if chromePeek {
				ui.Column(c).Absolute().Top(0).Left(0).Right(0).Background(p.WindowBG).Children(func() {
					a.render12TSessionTabBar(c, p)
					a.renderSessionTopBar(c, p, cs, stageStatus)
					ui.Box(c).Height(1).WidthPercent(100).Shrink(0).Background(p.Border)
				})
			} else {
				a.render12TFullscreenGrabHandle(c, p, cs)
			}
		}
		if cs != nil && strings.TrimSpace(cs.sessionToastText) != "" {
			bg, fg, border := badgeColors(p, cs.sessionToastTone)
			ui.Column(c).Absolute().Bottom(18).Left(0).Right(0).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Background(bg).Border(1, border).Radius(999).Padding(7, 14).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(7).Height(7).Radius(3.5).Background(fg)
					ui.Text(c, cs.sessionToastText).FontSize(11.5).FontWeight(600).TextColor(fg)
				})
			})
		}
		if cs != nil && !cs.ended.Load() && !cs.isFileManagerOpen() {
			cs.renderFileTransferCard(c, p)
		}
		a.render12TCloseAllTabsModal(c, p)
	})
}
func (cs *controllerSession) selectMonitor(id int) {
	if cs == nil || cs.channels.Control == nil {
		return
	}
	cs.selectedMonitor = id
	cs.status = fmt.Sprintf(tr("Switching to display %d"), id+1)
	_ = session.SendControl(cs.channels.Control, protocol.ControlMessage{Type: protocol.ControlSelectMonitor, MonitorID: id})
	if monitor, ok := cs.selectedMonitorInfo(); ok {
		cs.applyMonitorDefaults(monitor)
		cs.sendVideoSettings()
		if settings, ok := cs.currentVideoSettings(); ok {
			cs.status = fmt.Sprintf(tr("%d fps · %dx%d"), settings.FPS, settings.Width, settings.Height)
		}
	}
}

func (cs *controllerSession) selectedMonitorInfo() (protocol.MonitorInfo, bool) {
	for _, monitor := range cs.monitors {
		if monitor.ID == cs.selectedMonitor {
			return monitor, true
		}
	}
	return protocol.MonitorInfo{}, false
}

func (cs *controllerSession) applyMonitorDefaults(monitor protocol.MonitorInfo) {
	if cs.videoFPSIndex < 0 || cs.videoFPSIndex >= len(protocol.VideoFPSOptions) {
		cs.videoFPSIndex = protocol.FPSIndex(protocol.DefaultFPS(monitor.RefreshRate))
		if cs.videoFPSIndex < 0 {
			cs.videoFPSIndex = protocol.FPSIndex(60)
		}
	}
	cs.resolutionPresets = protocol.ResolutionPresets(monitor.Width, monitor.Height)
	cs.videoResolutionIndex = 0
}

func (cs *controllerSession) effectiveSharpText444() bool {
	if cs == nil || !cs.sharpText444 || cs.sharpTextDisabledForRelay() {
		return false
	}
	pref := cs.currentVideoCodecPreference()
	return pref == protocol.VideoCodecAuto || pref == protocol.VideoCodecVP9
}

func (cs *controllerSession) currentVideoSettings() (protocol.VideoSettings, bool) {
	if cs.videoFPSIndex < 0 || cs.videoFPSIndex >= len(protocol.VideoFPSOptions) || cs.videoResolutionIndex < 0 || cs.videoResolutionIndex >= len(cs.resolutionPresets) {
		return protocol.VideoSettings{}, false
	}
	preset := cs.resolutionPresets[cs.videoResolutionIndex]
	maxBitrateKbps := cs.effectiveSessionMaxBitrateKbps()
	codecPref := cs.currentVideoCodecPreference()
	chroma := ""
	if cs.effectiveSharpText444() {
		chroma = protocol.ChromaSubsampling444
	}
	return protocol.VideoSettings{
		FPS:               protocol.VideoFPSOptions[cs.videoFPSIndex],
		Width:             preset.Width,
		Height:            preset.Height,
		Codec:             codecPref,
		MaxBitrateKbps:    maxBitrateKbps,
		ChromaSubsampling: chroma,
		HideRemoteCursor:  !cs.showLocalCursor,
		EncoderSpeed:      protocol.NormalizeEncoderSpeed(cs.encoderSpeed),
	}, true
}

func (cs *controllerSession) videoCodecChoicesSnapshot() []protocol.VideoCodec {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return append([]protocol.VideoCodec(nil), cs.videoCodecChoices...)
}

func (cs *controllerSession) currentVideoCodecPreference() protocol.VideoCodec {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.videoCodecIndex >= 0 && cs.videoCodecIndex < len(cs.videoCodecChoices) {
		return cs.videoCodecChoices[cs.videoCodecIndex]
	}
	return protocol.VideoCodecAuto
}

func (cs *controllerSession) adoptActiveVideoCodec(codec protocol.VideoCodec) {
	if codec == protocol.VideoCodecAuto {
		cs.preferredVideoCodec = protocol.VideoCodecAuto
		cs.setVideoCodecIndex(0)
		return
	}
	choices := cs.videoCodecChoicesSnapshot()
	for index, choice := range choices {
		if choice == codec {
			cs.preferredVideoCodec = codec
			cs.setVideoCodecIndex(index)
			return
		}
	}
	cs.preferredVideoCodec = codec
	cs.setVideoCodecIndex(0)
}

func (cs *controllerSession) sendVideoSettings() {
	if cs == nil || cs.channels.Control == nil {
		return
	}
	settings, ok := cs.currentVideoSettings()
	if !ok {
		return
	}
	if settings.FPS > 0 {
		cs.targetVideoFPSAtomic.Store(int32(settings.FPS))
	}
	if settings.Width > 0 && settings.Height > 0 {
		cs.remoteVideoWidth.Store(int32(settings.Width))
		cs.remoteVideoHeight.Store(int32(settings.Height))
	}
	_ = session.SendControl(cs.channels.Control, protocol.ControlMessage{Type: protocol.ControlVideo, Video: &settings})
}

func (cs *controllerSession) currentScrollCoalesceInterval() time.Duration {
	if cs == nil {
		return scrollCoalesceInterval
	}
	return scrollCoalesceCadence(int(cs.targetVideoFPSAtomic.Load()))
}

func (cs *controllerSession) queueScroll(x, y float64, deltaX, deltaY int32) {
	if deltaX == 0 && deltaY == 0 {
		return
	}
	interval := cs.currentScrollCoalesceInterval()
	now := time.Now()
	cs.pointerMu.Lock()
	if cs.closed.Load() {
		cs.pointerMu.Unlock()
		return
	}
	if !cs.pendingScroll && (cs.lastScrollSentAt.IsZero() || now.Sub(cs.lastScrollSentAt) >= interval) {
		cs.lastScrollSentAt = now
		seq := cs.pointerSeq.Add(1)
		cs.pointerMu.Unlock()
		cs.sendInput(input.Event{Type: "mouse", Action: "wheel", X: x, Y: y, Delta: deltaY, DeltaX: deltaX, Seq: seq})
		return
	}
	cs.pendingScroll = true
	cs.pendingScrollPosX = x
	cs.pendingScrollPosY = y
	cs.pendingScrollDX = clampScrollDelta(cs.pendingScrollDX + deltaX)
	cs.pendingScrollDY = clampScrollDelta(cs.pendingScrollDY + deltaY)
	if cs.scrollTimer == nil {
		wait := interval
		if !cs.lastScrollSentAt.IsZero() {
			if rem := interval - now.Sub(cs.lastScrollSentAt); rem > 0 && rem < wait {
				wait = rem
			}
		}
		if wait < 500*time.Microsecond {
			wait = 500 * time.Microsecond
		}
		cs.scrollTimer = time.AfterFunc(wait, cs.flushScroll)
	}
	cs.pointerMu.Unlock()
}

func (cs *controllerSession) flushScroll() {
	cs.pointerMu.Lock()
	if cs.scrollTimer != nil {
		cs.scrollTimer.Stop()
		cs.scrollTimer = nil
	}
	if cs.closed.Load() || !cs.pendingScroll {
		cs.pendingScroll = false
		cs.pendingScrollDX = 0
		cs.pendingScrollDY = 0
		cs.pointerMu.Unlock()
		return
	}
	x, y := cs.pendingScrollPosX, cs.pendingScrollPosY
	dx, dy := cs.pendingScrollDX, cs.pendingScrollDY
	cs.pendingScroll = false
	cs.pendingScrollDX = 0
	cs.pendingScrollDY = 0
	var seq uint64
	if dx != 0 || dy != 0 {
		cs.lastScrollSentAt = time.Now()
		seq = cs.pointerSeq.Add(1)
	}
	cs.pointerMu.Unlock()
	if dx == 0 && dy == 0 {
		return
	}
	cs.sendInput(input.Event{Type: "mouse", Action: "wheel", X: x, Y: y, Delta: dy, DeltaX: dx, Seq: seq})
}

func (cs *controllerSession) cancelPendingScroll() {
	cs.pointerMu.Lock()
	cs.pendingScroll = false
	cs.pendingScrollDX = 0
	cs.pendingScrollDY = 0
	cs.lastScrollSentAt = time.Time{}
	if cs.scrollTimer != nil {
		cs.scrollTimer.Stop()
		cs.scrollTimer = nil
	}
	cs.pointerMu.Unlock()
}

func (cs *controllerSession) inputChannelOpen() bool {
	if cs == nil || cs.closed.Load() {
		return false
	}
	if cs.channelsBound.Load() {
		ch := cs.inputChAtomic.Load()
		if ch == nil {
			return false
		}
		return cs.inputReadyAtomic.Load() || ch.ReadyState() == webrtc.DataChannelStateOpen
	}
	cs.mu.Lock()
	ready := cs.inputReady
	ch := cs.channels.Input
	cs.mu.Unlock()
	if ch == nil {
		return false
	}
	return ready || ch.ReadyState() == webrtc.DataChannelStateOpen
}

func (cs *controllerSession) updateSessionUI(fn func()) {
	if cs == nil {
		fn()
		return
	}
	cs.markUIStateDirty()
	if cs.app != nil {
		if !cs.isActiveTab() {
			cs.app.tabsVersion.Add(1)
		}
		if win := cs.app.sessionWin.Load(); win != nil {
			win.Update(fn)
			return
		}
		cs.app.update(fn)
		return
	}
	fn()
}

func localizeRemoteError(code protocol.ErrorCode, message string) string {
	switch code {
	case protocol.ErrorCodeInputSecureDesktop:
		return tr("Remote PC is on the Windows lock screen or UAC prompt. Enable DeskPeer System Service in Settings on the remote PC to control lock screens and UAC.")
	case protocol.ErrorCodeInputPrivilege:
		lower := strings.ToLower(message)
		if strings.Contains(lower, "lock screen") || strings.Contains(lower, "deskpeer system service") {
			return tr("Remote PC is on the Windows lock screen or UAC prompt. Enable DeskPeer System Service in Settings on the remote PC to control lock screens and UAC.")
		}
		return tr("Remote input is blocked by Windows UIPI because an administrator window is active. Run DeskPeer as administrator on the remote PC, or switch to a standard window.")
	case protocol.ErrorCodeFileTransfer, protocol.ErrorCodeInputSASService, protocol.ErrorCodeDesktopUnavailable:
		return tr(strings.TrimSpace(message))
	default:
		return strings.TrimSpace(message)
	}
}

func (cs *controllerSession) setRemoteWarning(code protocol.ErrorCode, message string, ttl time.Duration) {
	if cs == nil || strings.TrimSpace(message) == "" {
		return
	}
	cs.mu.Lock()
	cs.remoteWarningCode = code
	cs.remoteWarning = message
	if ttl > 0 {
		cs.remoteWarningUntil = time.Now().Add(ttl)
	} else {
		cs.remoteWarningUntil = time.Time{}
	}
	cs.hasTransientDesktopWarning.Store(code == protocol.ErrorCodeDesktopUnavailable)
	cs.remoteInputBlockedWarning.Store(code == protocol.ErrorCodeInputPrivilege || code == protocol.ErrorCodeInputSecureDesktop || code == protocol.ErrorCodeAccessibilityPermission)
	cs.hasRemoteWarningAtomic.Store(true)
	cs.remoteWarningBound.Store(true)
	cs.mu.Unlock()
}

func (cs *controllerSession) clearRemoteWarningLocked() {
	cs.remoteWarningCode = ""
	cs.remoteWarning = ""
	cs.remoteWarningUntil = time.Time{}
	cs.hasTransientDesktopWarning.Store(false)
	cs.remoteInputBlockedWarning.Store(false)
	cs.hasRemoteWarningAtomic.Store(false)
	cs.remoteWarningBound.Store(true)
}

func (cs *controllerSession) clearRemoteWarning() {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	cs.clearRemoteWarningLocked()
	cs.mu.Unlock()
}

func (cs *controllerSession) dismissRemoteWarning() {
	if cs == nil {
		return
	}
	cs.clearRemoteWarning()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) expireRemoteWarningIfNeeded() {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	if cs.remoteWarning != "" && !cs.remoteWarningUntil.IsZero() && time.Now().After(cs.remoteWarningUntil) {
		cs.clearRemoteWarningLocked()
	}
	cs.mu.Unlock()
}

func (cs *controllerSession) activeRemoteWarning() (protocol.ErrorCode, string) {
	if cs == nil {
		return "", ""
	}
	if cs.remoteWarningBound.Load() && !cs.hasRemoteWarningAtomic.Load() {
		return "", ""
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.remoteWarning == "" {
		return "", ""
	}
	if !cs.remoteWarningUntil.IsZero() && time.Now().After(cs.remoteWarningUntil) {
		cs.clearRemoteWarningLocked()
		return "", ""
	}
	return cs.remoteWarningCode, cs.remoteWarning
}

func (cs *controllerSession) toggleLocalCursor() {
	if cs == nil {
		return
	}
	cs.showLocalCursor = !cs.showLocalCursor
	cs.sendVideoSettings()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleSharpText444() {
	if cs == nil {
		return
	}
	cs.sharpText444 = !cs.effectiveSharpText444()
	if cs.app != nil {
		cs.app.localPrefs.SharpText444 = cs.sharpText444
		_ = saveLocalPrefs(cs.app.localPrefs)
	}
	if cs.sharpText444 {
		// Sharp Text (4:4:4) uses VP9; if the user previously pinned a non-VP9
		// codec (e.g. AV1), return to Auto so 4:4:4 takes effect transparently.
		if pref := cs.currentVideoCodecPreference(); pref != protocol.VideoCodecAuto && pref != protocol.VideoCodecVP9 {
			cs.preferredVideoCodec = protocol.VideoCodecAuto
			cs.setVideoCodecIndex(0)
		}
		cs.status = tr("Sharp Text (4:4:4): On")
	} else {
		cs.status = tr("Sharp Text (4:4:4): Off")
	}
	cs.sendVideoSettings()
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) toggleSwapCmdCtrl() {
	if cs == nil {
		return
	}
	cs.swapCmdCtrl = !cs.swapCmdCtrl
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) hasHeldButton() bool {
	return cs.heldMouseButtonsCount.Load() > 0
}

func (cs *controllerSession) handleInput(c *ui.Context, ev ui.InputEvent) bool {
	if ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputKeyUp {
		if cs.tryHandleShortcutKeyEvent(ev) {
			cs.clearPendingTextKey()
			return true
		}
	}
	if ev.Kind == ui.InputPointerMove && cs.app != nil {
		cs.app.handleFullscreenChromePointerMove(cs, ev.Y, cs.hasHeldButton())
	} else if ev.Kind == ui.InputPointerDown && cs.app != nil {
		cs.app.handleFullscreenChromePointerDown(cs, ev.Y)
	}
	if !cs.inputChannelOpen() || cs.bitmap == nil {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerMove:
		if cs.fitMode == sessionFitActual {
			cs.updateActualPanOnPointer(c, ev.X, ev.Y)
		}
		x, y, inside, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		held := cs.hasHeldButton()
		if !ok || (!inside && !held) {
			return false
		}
		cs.inputMu.Lock()
		cs.lastPointerX, cs.lastPointerY = x, y
		cs.inputMu.Unlock()
		if held {
			cs.queueDragMove(x, y)
		} else {
			cs.queuePointerMove(x, y)
		}
		// Returning false avoids asking MyGo to rebuild and repaint the whole
		// session view on every 120-240 Hz pointer move; InputPointerDown
		// still returns true so drags remain captured until release.
		return false
	case ui.InputPointerDown:
		x, y, inside, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		if !ok || !inside {
			return false
		}
		cs.flushScroll()
		seq := cs.cancelPendingPointerMoveWithSeq()
		button := mouseButton(ev.Button)
		cs.inputMu.Lock()
		if cs.heldButtons == nil {
			cs.heldButtons = make(map[string]bool)
		}
		cs.heldButtons[button] = true
		cs.heldMouseButtonsCount.Store(int32(len(cs.heldButtons)))
		cs.lastPointerX, cs.lastPointerY = x, y
		cs.inputMu.Unlock()
		cs.sendInput(input.Event{Type: "mouse", Action: "down", X: x, Y: y, Button: button, Seq: seq})
		return true
	case ui.InputPointerUp:
		button := mouseButton(ev.Button)
		cs.flushScroll()
		x, y, _, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		cs.inputMu.Lock()
		if ok {
			cs.lastPointerX, cs.lastPointerY = x, y
		} else {
			if cs.lastPointerX == 0 && cs.lastPointerY == 0 {
				x, y = 0.5, 0.5
			} else {
				x, y = cs.lastPointerX, cs.lastPointerY
			}
		}
		delete(cs.heldButtons, button)
		cs.heldMouseButtonsCount.Store(int32(len(cs.heldButtons)))
		cs.inputMu.Unlock()
		seq := cs.flushPendingDragMoveWithSeq(true)
		cs.sendInput(input.Event{Type: "mouse", Action: "up", X: x, Y: y, Button: button, Seq: seq})
		return true
	case ui.InputScroll:
		x, y, inside, ok := cs.normalizedBounds(c, ev.X, ev.Y)
		if !ok || !inside {
			return false
		}
		cs.inputMu.Lock()
		deltaX, deltaY, nextRemX, nextRemY := scaleInputScrollDelta(
			runtime.GOOS, ev.Precise, float64(ev.DX), float64(ev.DY), cs.scrollRemX, cs.scrollRemY,
		)
		cs.scrollRemX = nextRemX
		cs.scrollRemY = nextRemY
		cs.inputMu.Unlock()
		if deltaY == 0 && deltaX == 0 {
			return false
		}
		if ev.Precise {
			cs.flushPendingDragMove()
			cs.queueScroll(x, y, deltaX, deltaY)
		} else {
			cs.flushScroll()
			seq := cs.flushPendingDragMoveWithSeq(true)
			cs.sendInput(input.Event{Type: "mouse", Action: "wheel", X: x, Y: y, Delta: deltaY, DeltaX: deltaX, Seq: seq})
		}
		// Returning false avoids triggering 60-120 Hz full-window UI rebuilds on
		// trackpad/wheel scrolling, matching InputPointerMove above.
		return false
	case ui.InputKeyDown, ui.InputKeyUp:
		cs.flushScroll()
		return cs.handleKey(ev)
	case ui.InputCompose:
		return cs.handleComposeInput(ev.Text)
	case ui.InputText:
		return cs.handleTextInput(ev.Text)
	case ui.InputCommand:
		return cs.handleEditCommand(ev.Text)
	}
	return false
}

func hasNonASCII(text string) bool {
	for _, r := range text {
		if r > 0x7f {
			return true
		}
	}
	return false
}

func (cs *controllerSession) handleEditCommand(command string) bool {
	mod := "ctrl"
	if strings.EqualFold(cs.targetPlatform, "darwin") {
		mod = "super"
	}
	sendShortcut := func(mods []string, code uint32, key string) bool {
		for _, m := range mods {
			cs.sendInput(input.Event{Type: "key", Action: "down", Key: m})
		}
		cs.sendInput(input.Event{Type: "key", Action: "down", Code: code, Key: key})
		cs.sendInput(input.Event{Type: "key", Action: "up", Code: code, Key: key})
		for i := len(mods) - 1; i >= 0; i-- {
			cs.sendInput(input.Event{Type: "key", Action: "up", Key: mods[i]})
		}
		return true
	}
	switch command {
	case "copy":
		return sendShortcut([]string{mod}, uint32(ui.CodeKeyC), "c")
	case "cut":
		return sendShortcut([]string{mod}, uint32(ui.CodeKeyX), "x")
	case "paste", "pasteAndMatchStyle":
		return sendShortcut([]string{mod}, uint32(ui.CodeKeyV), "v")
	case "selectAll":
		return sendShortcut([]string{mod}, uint32(ui.CodeKeyA), "a")
	case "undo":
		return sendShortcut([]string{mod}, uint32(ui.CodeKeyZ), "z")
	case "redo":
		if mod == "super" {
			return sendShortcut([]string{"super", "shift"}, uint32(ui.CodeKeyZ), "z")
		}
		return sendShortcut([]string{"ctrl"}, uint32(ui.CodeKeyY), "y")
	case "delete":
		return sendShortcut(nil, uint32(ui.CodeBackspace), "backspace")
	default:
		return false
	}
}

func resolveInputKeyCode(ev ui.InputEvent) uint32 {
	code := uint32(ev.Code)
	if code == 0 && ev.Key != ui.KeyUnknown {
		code = uint32(keyNameCode(ev.Key))
	}
	if code == 0 && ev.PhysicalKey != ui.KeyUnknown {
		code = uint32(keyNameCode(ev.PhysicalKey))
	}
	return code
}

func (cs *controllerSession) isIMEComposing() bool {
	if cs == nil {
		return false
	}
	cs.inputMu.Lock()
	composing := cs.imeComposing
	cs.inputMu.Unlock()
	return composing
}

func (cs *controllerSession) suppressShortcutCode(code uint32) {
	if cs == nil || code == 0 {
		return
	}
	cs.inputMu.Lock()
	if cs.suppressedShortcutKeys == nil {
		cs.suppressedShortcutKeys = make(map[uint32]bool)
	}
	cs.suppressedShortcutKeys[code] = true
	cs.inputMu.Unlock()
}

func (cs *controllerSession) consumeSuppressedShortcutCode(code uint32) bool {
	if cs == nil || code == 0 {
		return false
	}
	cs.inputMu.Lock()
	suppressed := cs.suppressedShortcutKeys[code]
	if suppressed {
		delete(cs.suppressedShortcutKeys, code)
	}
	cs.inputMu.Unlock()
	return suppressed
}

func (cs *controllerSession) tryHandleShortcutKeyEvent(ev ui.InputEvent) bool {
	if cs == nil {
		return false
	}
	code := resolveInputKeyCode(ev)
	if ev.Kind == ui.InputKeyUp {
		return cs.consumeSuppressedShortcutCode(code)
	}
	if ev.Kind != ui.InputKeyDown || cs.app == nil || cs.isIMEComposing() {
		return false
	}
	if cs.tryHandleTabNavigationKeyEvent(ev) {
		return true
	}
	if actionID, matched := matchShortcutAction(cs.app.shortcutPrefs(), ev); matched {
		cs.suppressShortcutCode(code)
		cs.releaseHeldKeys()
		cs.executeSessionShortcut(actionID)
		cs.markUIStateDirty()
		return true
	}
	return false
}

func (a *app) registerSessionWindowShortcuts(c *ui.Context, cs *controllerSession) {
	a.registerCachedSessionWindowShortcuts(c, cs)
}

func (a *app) executePreSessionShortcut(actionID string) {
	if a == nil {
		return
	}
	switch actionID {
	case shortcutToggleFullscreen:
		if win := a.sessionWin.Load(); win != nil {
			win.ToggleFullScreen()
		}
	case shortcutBossMinimize:
		if win := a.sessionWin.Load(); win != nil {
			win.Minimize()
		}
	case shortcutDisconnect:
		a.closeSession()
	}
}

func (cs *controllerSession) releaseHeldKeys() {
	if cs == nil {
		return
	}
	cs.inputMu.Lock()
	keys := make([]heldKey, 0, len(cs.heldKeys))
	for k := range cs.heldKeys {
		keys = append(keys, k)
	}
	cs.heldKeys = make(map[heldKey]bool)
	cs.textKeys = make(map[uint32]bool)
	cs.pendingTextKey = nil
	cs.inputMu.Unlock()
	for _, k := range keys {
		cs.sendInput(input.Event{Type: "key", Action: "up", Code: k.Code, Key: k.Key})
	}
}

func (cs *controllerSession) cycleMonitor() {
	if cs == nil {
		return
	}
	if len(cs.monitors) <= 1 {
		cs.showSessionToast(tr("Only one remote display available"), badgeNeutral)
		return
	}
	nextIdx := 0
	for i, m := range cs.monitors {
		if m.ID == cs.selectedMonitor {
			nextIdx = (i + 1) % len(cs.monitors)
			break
		}
	}
	target := cs.monitors[nextIdx]
	cs.selectMonitor(target.ID)
	cs.showSessionToast(fmt.Sprintf(tr("Switched to display %d"), target.ID+1), badgeNeutral)
	cs.updateSessionUI(func() {})
}

func (cs *controllerSession) executeSessionShortcut(actionID string) bool {
	if cs == nil || cs.closed.Load() {
		return false
	}
	switch actionID {
	case shortcutToggleFullscreen:
		if cs.app != nil {
			if win := cs.app.sessionWin.Load(); win != nil {
				nextFS := !win.IsFullScreen()
				if !nextFS {
					cs.app.reconcileFullscreenChrome(false)
				}
				win.SetFullScreen(nextFS)
			}
			cs.markUIStateDirty()
		}
		cs.showSessionToast(tr("Toggled full screen"), badgeNeutral)
		return true
	case shortcutSwitchMonitor:
		cs.cycleMonitor()
		return true
	case shortcutSendCtrlAltDel:
		if !cs.permissionSnapshot().Keyboard {
			cs.showSessionToast(tr("Keyboard control is disabled for this session"), badgeDanger)
			return true
		}
		cs.sendCtrlAltDel()
		cs.showSessionToast(tr("Sent Ctrl+Alt+Del"), badgeNeutral)
		return true
	case shortcutSendFile:
		if !cs.filesAvailable() || !cs.permissionSnapshot().Files {
			cs.showSessionToast(tr("File transfer is unavailable for this session"), badgeNeutral)
			return true
		}
		cs.toggleFileManager()
		return true
	case shortcutToggleSystemAudio:
		if !cs.permissionSnapshot().AudioSystem {
			cs.showSessionToast(tr("System audio permission is off"), badgeNeutral)
			return true
		}
		cs.toggleAudio(audio.SourceSystem)
		cs.showSessionToast(cs.audioLabel(audio.SourceSystem), badgeNeutral)
		return true
	case shortcutToggleMic:
		if !cs.permissionSnapshot().AudioMic {
			cs.showSessionToast(tr("Microphone permission is off"), badgeNeutral)
			return true
		}
		cs.toggleAudio(audio.SourceMicrophone)
		cs.showSessionToast(cs.audioLabel(audio.SourceMicrophone), badgeNeutral)
		return true
	case shortcutToggleLocalCursor:
		cs.toggleLocalCursor()
		if cs.showLocalCursor {
			cs.showSessionToast(tr("Local cursor shown"), badgeNeutral)
		} else {
			cs.showSessionToast(tr("Local cursor hidden"), badgeNeutral)
		}
		return true
	case shortcutToggleDiagnostics:
		open := !cs.diagnosticsOpen.Load()
		cs.diagnosticsOpen.Store(open)
		cs.updateSessionUI(func() {})
		return true
	case shortcutBossMinimize:
		cs.releaseAll()
		if cs.app != nil {
			if win := cs.app.sessionWin.Load(); win != nil {
				win.Minimize()
			}
		}
		return true
	case shortcutDisconnect:
		cs.releaseAll()
		if cs.app != nil {
			cs.app.closeSession()
		}
		return true
	default:
		return false
	}
}

func (cs *controllerSession) sendInput(event input.Event) {
	if !cs.inputAllowed(event.Type) {
		return
	}
	if cs.inputSender != nil {
		cs.inputSender(event)
		return
	}
	if event.Type == "mouse" && event.Action == "move" {
		cs.sendInputDirect(event)
		return
	}
	cs.enqueueOrderedInput(event)
}

func (cs *controllerSession) permissionSnapshot() protocol.Permissions {
	cs.permissionsMu.RLock()
	defer cs.permissionsMu.RUnlock()
	return cs.permissions
}

func (cs *controllerSession) inputAllowed(eventType string) bool {
	permissions := cs.permissionSnapshot()
	switch eventType {
	case "mouse":
		return permissions.Mouse
	case "key", "text":
		return permissions.Keyboard
	default:
		return true
	}
}

func (cs *controllerSession) setPermissions(permissions protocol.Permissions) {
	permissions = permissions.Normalized()
	cs.permissionsMu.Lock()
	hadFiles := cs.permissions.Files
	cs.permissions = permissions
	cs.permissionsMu.Unlock()
	if !permissions.AudioSystem {
		cs.audioSystemOn.Store(false)
	}
	if !permissions.AudioMic {
		cs.audioMicOn.Store(false)
	}
	cs.applyEffectiveAudioMute()
	if !permissions.Clipboard {
		cs.clipboardSyncEnabled.Store(false)
		cs.cancelClipboardFiles()
	}
	if hadFiles && !permissions.Files {
		cs.handleFilesPermissionRevoked()
	}
}

func (cs *controllerSession) normalized(c *ui.Context, localX, localY float32) (float64, float64, bool) {
	nx, ny, inside, ok := cs.normalizedBounds(c, localX, localY)
	return nx, ny, inside && ok
}

func (cs *controllerSession) normalizedBounds(c *ui.Context, localX, localY float32) (float64, float64, bool, bool) {
	if cs.bitmap == nil {
		return 0, 0, false, false
	}
	bounds := cs.screen.Bounds(c)
	w, h := cs.bitmap.Size()
	if bounds.W <= 0 || bounds.H <= 0 || w <= 0 || h <= 0 {
		return 0, 0, false, false
	}
	if cs.fitMode == sessionFitActual {
		dipW, dipH := cs.actualModeDipSize()
		if dipW <= 0 || dipH <= 0 {
			return 0, 0, false, false
		}
		offX, offY := computeActualPixelPlacementSnapped(bounds.W, bounds.H, dipW, dipH, cs.actualPanX, cs.actualPanY, cs.displayScaleFactor())
		rx := localX - offX
		ry := localY - offY
		inside := localX >= 0 && localY >= 0 && localX <= bounds.W && localY <= bounds.H && rx >= 0 && ry >= 0 && rx <= dipW && ry <= dipH
		nx := min(max(float64(rx/dipW), 0), 1)
		ny := min(max(float64(ry/dipH), 0), 1)
		return nx, ny, inside, true
	}
	if cs.fitMode == sessionFitFill {
		inside := localX >= 0 && localY >= 0 && localX <= bounds.W && localY <= bounds.H
		nx := min(max(float64(localX/bounds.W), 0), 1)
		ny := min(max(float64(localY/bounds.H), 0), 1)
		return nx, ny, inside, true
	}
	scale := bounds.W / float32(w)
	if bounds.H/float32(h) < scale {
		scale = bounds.H / float32(h)
	}
	drawW := float32(w) * scale
	drawH := float32(h) * scale
	offsetX := (bounds.W - drawW) / 2
	offsetY := (bounds.H - drawH) / 2
	rx := localX - offsetX
	ry := localY - offsetY
	inside := rx >= 0 && ry >= 0 && rx <= drawW && ry <= drawH
	nx := min(max(float64(rx/drawW), 0), 1)
	ny := min(max(float64(ry/drawH), 0), 1)
	return nx, ny, inside, true
}

func (a *app) closeSession() {
	if a == nil {
		return
	}
	if a.session != nil {
		a.closeSessionTab(a.session.id)
		return
	}
	a.closeAllSessions()
}

const (
	sessionRequestTimeout     = 20 * time.Second
	sessionNegotiationTimeout = 20 * time.Second
	sessionWSPingInterval     = 25 * time.Second
	sessionWSPingTimeout      = 10 * time.Second
)

func (cs *controllerSession) startRequestTimeout(timeout time.Duration) {
	if timeout <= 0 {
		timeout = sessionRequestTimeout
	}
	cs.mu.Lock()
	if cs.closed.Load() || cs.mediaConnected.Load() || cs.offerSent {
		cs.mu.Unlock()
		return
	}
	if cs.requestTimer != nil {
		cs.requestTimer.Stop()
	}
	cs.requestTimer = time.AfterFunc(timeout, cs.handleRequestTimeout)
	cs.mu.Unlock()
}

func (cs *controllerSession) stopRequestTimeout() {
	cs.mu.Lock()
	timer := cs.requestTimer
	cs.requestTimer = nil
	cs.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

func (cs *controllerSession) handleRequestTimeout() {
	cs.mu.Lock()
	if cs.closed.Load() || cs.mediaConnected.Load() || cs.offerSent {
		cs.mu.Unlock()
		return
	}
	cs.mu.Unlock()
	log.Printf("session %s request timed out waiting for remote approval/response", cs.id)
	cs.failActiveSession(tr("Timed out waiting for the remote host to respond."), "Session timed out")
}

func (cs *controllerSession) wsKeepaliveLoop() {
	if cs.ws == nil {
		return
	}
	ticker := time.NewTicker(sessionWSPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-cs.done:
			return
		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(context.Background(), sessionWSPingTimeout)
			err := cs.ws.Ping(pingCtx)
			cancel()
			if err != nil {
				_ = cs.ws.Close()
				return
			}
		}
	}
}

func negotiationTimeoutReason(hasAnswer, p2pOnly, forceRelay bool) string {
	if !hasAnswer {
		return tr("The remote device accepted the session, but did not return a WebRTC answer. Check the target PC's DeskPeer Agent log.")
	}
	if p2pOnly {
		return tr("P2P direct connection timed out (NAT or firewall may be blocking UDP). TURN relay is disabled by default; switch Transport to TURN relay and retry.")
	}
	if forceRelay {
		return tr("TURN relay media negotiation timed out. Check network connectivity to the TURN server or switch to P2P.")
	}
	return tr("WebRTC media negotiation timed out while exchanging ICE candidates. Check network or firewall settings on both devices.")
}

func (cs *controllerSession) startNegotiationTimeout(timeout time.Duration) {
	if timeout <= 0 {
		timeout = sessionNegotiationTimeout
	}
	cs.mu.Lock()
	if cs.closed.Load() || cs.mediaConnected.Load() {
		cs.mu.Unlock()
		return
	}
	if cs.negotiationTimer != nil {
		cs.negotiationTimer.Stop()
	}
	cs.negotiationTimer = time.AfterFunc(timeout, cs.handleNegotiationTimeout)
	cs.mu.Unlock()
}

func (cs *controllerSession) stopNegotiationTimeout() {
	cs.mu.Lock()
	timer := cs.negotiationTimer
	cs.negotiationTimer = nil
	cs.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
}

func formatP2PNetDiag(localNAT, peerNAT string, localSrflx, remoteSrflx int) string {
	return formatP2PNetDiagDetailed(localNAT, peerNAT, localSrflx, remoteSrflx, false, 0, 0)
}

func formatP2PNetDiagDetailed(localNAT, peerNAT string, localSrflx, remoteSrflx int, localMultiIP bool, localIPv6, remoteIPv6 int) string {
	if localNAT == "" && peerNAT == "" && localSrflx == 0 && remoteSrflx == 0 && !localMultiIP && localIPv6 == 0 && remoteIPv6 == 0 {
		return ""
	}
	if localNAT == "" {
		localNAT = natprobe.TypeUnknown
	}
	if peerNAT == "" {
		peerNAT = natprobe.TypeUnknown
	}
	extra := ""
	if localMultiIP {
		extra += ", multi-ip"
	}
	if localIPv6 > 0 || remoteIPv6 > 0 {
		extra += fmt.Sprintf("; v6: %d/%d", localIPv6, remoteIPv6)
	}
	return fmt.Sprintf(" [NAT: local=%s, remote=%s; srflx: local=%d, remote=%d%s]", localNAT, peerNAT, localSrflx, remoteSrflx, extra)
}

func formatNegotiationTimeoutReason(hasAnswer, p2pOnly, forceRelay bool, localNAT, peerNAT string, localSrflx, remoteSrflx int) string {
	base := negotiationTimeoutReason(hasAnswer, p2pOnly, forceRelay)
	if !hasAnswer || !p2pOnly {
		return base
	}
	return base + formatP2PNetDiag(localNAT, peerNAT, localSrflx, remoteSrflx)
}

func (cs *controllerSession) handleNegotiationTimeout() {
	cs.mu.Lock()
	if cs.closed.Load() || cs.mediaConnected.Load() {
		cs.mu.Unlock()
		return
	}
	hasAnswer := cs.remoteDescriptionReady
	localNAT := cs.localNATType
	localStep := cs.localNATStep
	localMultiIP := cs.localNATMultiIP
	peerNAT := cs.peerNATType
	peerStep := cs.peerNATStep
	localHosts := cs.localHostCands
	localSrflx := cs.localSrflxCands
	localIPv6 := cs.localIPv6Cands
	remoteHosts := cs.remoteHostCands
	remoteSrflx := cs.remoteSrflxCands
	remoteIPv6 := cs.remoteIPv6Cands
	iceState := cs.lastICEState
	cs.mu.Unlock()

	reason := negotiationTimeoutReason(hasAnswer, cs.p2pOnly, cs.forceRelay)
	if hasAnswer && cs.p2pOnly {
		reason += formatP2PNetDiagDetailed(localNAT, peerNAT, localSrflx, remoteSrflx, localMultiIP, localIPv6, remoteIPv6)
	}
	log.Printf("session %s negotiation timed out (has_answer=%t ice_state=%s local_nat=%s/%d multi_ip=%v peer_nat=%s/%d local_cands=host:%d,srflx:%d,v6:%d remote_cands=host:%d,srflx:%d,v6:%d): %s",
		cs.id, hasAnswer, iceState, localNAT, localStep, localMultiIP, peerNAT, peerStep, localHosts, localSrflx, localIPv6, remoteHosts, remoteSrflx, remoteIPv6, reason)
	if cs.trySilentP2PRetry("negotiation timed out") {
		return
	}
	cs.failActiveSession(reason, "Session failed")
}

func (cs *controllerSession) getUnattendedPIN() string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.unattendedPIN
}

func (cs *controllerSession) getLocalID() string {
	if cs == nil {
		return ""
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.localID
}

func (cs *controllerSession) closeSignalingSync(timeout time.Duration) {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	shared := cs.useSharedSignal
	localID := cs.localID
	ws := cs.ws
	cs.mu.Unlock()
	if shared {
		cs.wsCloseOnce.Do(func() {
			end, err := protocol.NewEnvelope(protocol.TypeSessionEnd, cs.id, localID, cs.targetID, protocol.SessionEndPayload{Reason: "controller closed"})
			if err == nil && cs.app != nil && cs.app.signalMux != nil {
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				_ = cs.app.signalMux.Send(ctx, end)
				cancel()
			}
			if cs.app != nil && cs.app.signalMux != nil {
				cs.app.signalMux.Unregister(cs.id)
			}
		})
		return
	}
	if ws == nil {
		return
	}
	cs.wsCloseOnce.Do(func() {
		end, err := protocol.NewEnvelope(protocol.TypeSessionEnd, cs.id, localID, cs.targetID, protocol.SessionEndPayload{Reason: "controller closed"})
		if err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			_ = ws.Send(ctx, end)
			cancel()
		}
		_ = ws.Close()
	})
}

func (cs *controllerSession) eligibleForSilentP2PRetry() bool {
	if cs == nil || cs.app == nil || !cs.p2pOnly || cs.p2pRetryAttempt != 0 || cs.mediaConnected.Load() {
		return false
	}
	cs.mu.Lock()
	hasAnswer := cs.remoteDescriptionReady
	mode := cs.requestMode
	cs.mu.Unlock()
	if !hasAnswer {
		return false
	}
	if cs.guestMode {
		return mode == protocol.SessionModeUnattended
	}
	uid := cs.userID
	if uid == "" {
		uid = cs.app.user.ID
	}
	if uid == "" {
		return false
	}
	return mode == protocol.SessionModeTrusted || mode == protocol.SessionModeUnattended
}

func (cs *controllerSession) trySilentP2PRetry(reason string) bool {
	if !cs.eligibleForSilentP2PRetry() {
		return false
	}
	if !cs.retrying.CompareAndSwap(false, true) {
		return true
	}
	retryTargetID := cs.targetID
	retryPIN := cs.getUnattendedPIN()
	retryUnattended := retryPIN != ""
	retryKind := cs.sessionKind()
	retryShellID := cs.activeShellID()
	retryGuestMode := cs.guestMode
	retryGuestLocalID := cs.getLocalID()
	retryGuestClient := cs.guestClient
	retryTargetDev := client.Device{
		ID:        cs.targetID,
		Name:      cs.targetName,
		Platform:  cs.targetPlatform,
		PublicKey: cs.targetPublicKey,
		Online:    true,
	}
	log.Printf("session %s P2P failed (%s); auto-retrying P2P once", cs.id, reason)
	if natprobe.Default().Cached().Type == natprobe.TypeUnknown {
		natprobe.Default().Invalidate()
	}
	cs.closeSignalingSync(400 * time.Millisecond)
	cs.app.update(func() {
		if !cs.app.hasSession(cs) {
			return
		}
		cs.app.busy = false
		cs.app.err = ""
		cs.app.pendingShellID = retryShellID
		retryStatus := tr("P2P direct connection blocked; retrying once automatically…")
		cs.app.status = retryStatus
		params := sessionStartParams{
			attempt:       1,
			targetID:      retryTargetID,
			pinOverride:   retryPIN,
			initialStatus: retryStatus,
			unattended:    retryUnattended,
			sessionKind:   retryKind,
			replaceTabID:  cs.id,
		}
		if retryGuestMode {
			params.forceGuestMode = true
			params.targetOverride = &retryTargetDev
			params.guestLocalID = retryGuestLocalID
			params.guestClient = retryGuestClient
		}
		cs.app.startSessionInTab(params)
	})
	return true
}

func (cs *controllerSession) endActiveSessionWithNotice(errMsg, appStatus, csStatus string) {
	if cs == nil || cs.app == nil || cs.closed.Load() {
		return
	}
	cs.app.update(func() {
		if cs.app.hasSession(cs) && !cs.closed.Load() {
			cs.app.markSessionTabEnded(cs, errMsg, appStatus, csStatus, false)
		}
	})
}

func (cs *controllerSession) failActiveSession(reason, appStatus string) {
	if cs == nil || cs.app == nil {
		return
	}
	cs.app.update(func() {
		if cs.app.hasSession(cs) {
			cs.app.markSessionTabEnded(cs, reason, appStatus, reason, !cs.forceRelay)
		}
	})
}

func (a *app) localIdentity() *identity.Identity {
	if a == nil {
		return nil
	}
	a.identityMu.Lock()
	defer a.identityMu.Unlock()
	return a.identity
}

func (cs *controllerSession) handleSignalAnswer(env protocol.Envelope) error {
	var payload protocol.SignalPayload
	if err := env.DecodePayload(&payload); err != nil {
		return err
	}
	if !cs.guestMode && !securemsg.HasEd25519PublicKey(cs.targetPublicKey) {
		return errors.New("verify DTLS fingerprint: target device is missing signing key")
	}
	if securemsg.HasEd25519PublicKey(cs.targetPublicKey) {
		if err := securemsg.VerifySDPFingerprint(cs.targetPublicKey, cs.id, cs.targetID, cs.localID, "answer", payload.SDP, payload.FingerprintSignature); err != nil {
			return fmt.Errorf("verify DTLS fingerprint: %w", err)
		}
	}
	if err := cs.peer.SetAnswer(webrtc.SessionDescription{Type: webrtc.SDPTypeAnswer, SDP: payload.SDP}); err != nil {
		return err
	}
	cs.mu.Lock()
	cs.remoteDescriptionReady = true
	pending := cs.pendingRemoteICE
	cs.pendingRemoteICE = nil
	cs.mu.Unlock()
	session.SortICECandidatesIPv6First(pending)
	for _, candidate := range pending {
		_ = cs.peer.AddICECandidate(candidate)
	}
	if cs.app != nil {
		cs.updateSessionUI(func() {
			if cs.app.hasSession(cs) && !cs.mediaConnected.Load() {
				cs.status = "Exchanging ICE candidates…"
			}
		})
	}
	return nil
}

func (cs *controllerSession) receiveLoop() {
	go cs.wsKeepaliveLoop()
	for {
		env, err := cs.ws.Receive(context.Background())
		if err != nil {
			cs.handleSignalConnectionDropped()
			return
		}
		if !cs.handleSignalEnvelope(env) {
			return
		}
	}
}

func (cs *controllerSession) receiveMuxLoop(inbox <-chan protocol.Envelope, dropCh <-chan struct{}) {
	for {
		select {
		case <-cs.done:
			return
		case <-dropCh:
			if cs.handleSignalConnectionDropped() {
				return
			}
		case env, ok := <-inbox:
			if !ok {
				return
			}
			if !cs.handleSignalEnvelope(env) {
				return
			}
		}
	}
}

func (cs *controllerSession) handleSignalConnectionDropped() bool {
	if !cs.closed.Load() && !cs.mediaConnected.Load() {
		cs.failActiveSession(tr("Signaling connection lost before media connected."), "Session failed")
		return true
	}
	cs.app.update(func() {
		if cs.app.hasSession(cs) {
			cs.status = "Signal lost; media may continue"
			if cs.app.session == cs {
				cs.app.status = "Control plane signal lost"
			}
		}
	})
	return !cs.useSharedSignal
}

func (cs *controllerSession) handleSignalEnvelope(env protocol.Envelope) bool {
	switch env.Type {
	case protocol.TypeSignalAnswer, protocol.TypeSignalICE, protocol.TypeSessionAccept, protocol.TypeSessionReject, protocol.TypeSessionEnd:
		if env.SessionID != cs.id {
			return true
		}
	case protocol.TypeError:
		if env.SessionID != "" && env.SessionID != cs.id {
			return true
		}
	}
	switch env.Type {
	case protocol.TypeSignalAnswer:
		if err := cs.handleSignalAnswer(env); err != nil {
			log.Printf("session %s set answer failed: %v", cs.id, err)
			cs.failActiveSession(formatSessionAnswerError(err), "Session failed")
			return false
		}
	case protocol.TypeSignalICE:
		var payload protocol.ICEPayload
		if err := env.DecodePayload(&payload); err != nil {
			return true
		}
		cs.handleRemoteICECandidate(payload)
	case protocol.TypeSessionAccept:
		var payload protocol.SessionAcceptPayload
		_ = env.DecodePayload(&payload)
		if len(payload.Capabilities) > 0 {
			cs.peerMultiSession.Store(protocol.HasCapability(payload.Capabilities, protocol.CapabilityMultiSession))
			cs.peerVideoPause.Store(protocol.HasCapability(payload.Capabilities, protocol.CapabilityVideoPause))
			if cs.app != nil {
				cs.app.recordPeerCapabilities(cs.targetID, payload.Capabilities)
			}
		}
		if payload.NATType != "" || payload.NATPortStep != 0 {
			log.Printf("session %s peer NAT hint: type=%s step=%d", cs.id, payload.NATType, payload.NATPortStep)
			cs.mu.Lock()
			cs.peerNATType = payload.NATType
			cs.peerNATStep = payload.NATPortStep
			cs.mu.Unlock()
			cs.peer.SetPeerNAT(payload.NATType, payload.NATPortStep)
		}
		log.Printf("session %s accepted after %s (headless=%v kind=%s caps=%v)", cs.id, time.Since(cs.startedAt), payload.Headless, payload.SessionKind, payload.Capabilities)
		if !cs.applySessionAcceptPayload(payload) {
			return false
		}
		cs.stopRequestTimeout()
		cs.startNegotiationTimeout(sessionNegotiationTimeout)
		cs.beginOffer(payload.VideoCodecs)
		cs.updateSessionUI(func() {
			if cs.app.hasSession(cs) && !cs.mediaConnected.Load() {
				cs.status = "Accepted"
			}
		})
	case protocol.TypeSessionReject:
		var payload protocol.SessionAcceptPayload
		if err := env.DecodePayload(&payload); err != nil {
			return true
		}
		reason := payload.Reason
		if reason == "" {
			reason = tr("The remote device declined the session.")
		} else {
			reason = formatSignalingError(reason)
		}
		cs.app.update(func() {
			if cs.app.hasSession(cs) {
				cs.app.markSessionTabEnded(cs, reason, "Session declined", tr("Declined: ")+reason, false)
			}
		})
		return false
	case protocol.TypeSessionEnd:
		var payload protocol.SessionEndPayload
		_ = env.DecodePayload(&payload)
		reason := strings.TrimSpace(payload.Reason)
		notice := tr("The remote device ended the session.")
		if reason != "" {
			notice = trf("Remote session ended: %s", formatSignalingError(reason))
		}
		log.Printf("session %s ended by peer: reason=%q", cs.id, reason)
		cs.endActiveSessionWithNotice(notice, "Closed by peer", "Closed by peer")
		return false
	case protocol.TypeError:
		var payload protocol.ErrorPayload
		_ = env.DecodePayload(&payload)
		msg := formatSignalingError(payload.Message)
		if msg == "" {
			msg = tr("The remote device reported an error.")
		}
		if !cs.mediaConnected.Load() {
			log.Printf("session %s signaling error before connect: %s", cs.id, msg)
			cs.failActiveSession(msg, "Session failed")
			return false
		}
		cs.updateSessionUI(func() {
			cs.status = tr("Error: ") + msg
		})
	case protocol.TypePreferencesUpdate, protocol.TypePresenceUpdate:
		if cs.app != nil {
			cs.app.handleAccountSyncEnvelope(env)
		}
	}
	return true
}

func (cs *controllerSession) sendSignal(messageType protocol.Type, payload any) error {
	cs.mu.Lock()
	localID := cs.localID
	shared := cs.useSharedSignal
	ws := cs.ws
	cs.mu.Unlock()
	env, err := protocol.NewEnvelope(messageType, cs.id, localID, cs.targetID, payload)
	if err != nil {
		return err
	}
	if shared {
		if cs.app == nil || cs.app.signalMux == nil {
			return errors.New("signal connection is not ready")
		}
		return cs.app.signalMux.Send(context.Background(), env)
	}
	if ws == nil {
		return errors.New("signal connection is not ready")
	}
	return ws.Send(context.Background(), env)
}

func (cs *controllerSession) beginOffer(agentCodecs []protocol.VideoCodec) {
	if cs == nil {
		return
	}
	cs.mu.Lock()
	if cs.offerSent {
		cs.mu.Unlock()
		return
	}
	cs.offerSent = true
	cs.mu.Unlock()
	if !cs.setupOfferVideoCodecs(agentCodecs) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	offer, err := cs.peer.CreateOffer(ctx)
	if err != nil {
		cs.failActiveSession(tr("Could not create the video offer: ")+err.Error(), "Session failed")
		return
	}
	signalPayload := protocol.SignalPayload{Type: "offer", SDP: offer.SDP}
	if !cs.guestMode {
		id := cs.app.localIdentity()
		if id == nil {
			cs.failActiveSession(readableError(identity.ErrIncomplete), "Session failed")
			return
		}
		sig, err := securemsg.SignSDPFingerprint(id, cs.id, cs.localID, cs.targetID, "offer", offer.SDP)
		if err != nil {
			cs.failActiveSession(formatSessionSignOfferError(err), "Session failed")
			return
		}
		signalPayload.FingerprintSignature = sig
	}
	if err := cs.sendSignal(protocol.TypeSignalOffer, signalPayload); err != nil {
		cs.failActiveSession(tr("Could not send the video offer: ")+err.Error(), "Session failed")
		return
	}
	log.Printf("session %s offer sent after %s", cs.id, time.Since(cs.startedAt))
	cs.markLocalICEReady()
}

func (cs *controllerSession) close() {
	cs.cancelClipboardFiles()
	cs.fileMu.Lock()
	cs.fileClosed = true
	fileRx := cs.fileRx
	cs.fileRx = nil
	cs.fileMu.Unlock()
	if fileRx != nil {
		_ = fileRx.Close()
	}
	if cs.closed.Swap(true) {
		return
	}
	cs.inputReadyAtomic.Store(false)
	cs.pointerReadyAtomic.Store(false)
	cs.mu.Lock()
	cs.inputReady = false
	cs.pointerReady = false
	cs.unattendedPIN = ""
	decoderCancel := cs.videoDecoderCancel
	peer := cs.peer
	cs.peer = nil
	cs.mu.Unlock()
	cs.clearVideoPresentFrames()
	if decoderCancel != nil {
		decoderCancel()
	}
	cs.cancelPendingPointerMove()
	cs.cancelPendingScroll()
	cs.stopPrescaleTimer()
	cs.stopRequestTimeout()
	cs.stopNegotiationTimeout()
	cs.bgPauseMu.Lock()
	if cs.bgPauseTimer != nil {
		cs.bgPauseTimer.Stop()
		cs.bgPauseTimer = nil
	}
	cs.bgPauseMu.Unlock()
	cs.closeAgentPTY()
	cs.closeRemoteTerminal()
	cs.cleanupAgentTimers()
	cs.cleanupTerminalTimers()
	cs.stopWinKeyHook()
	cs.releaseAll()
	cs.closeDone()
	go func() {
		cs.stopVideoDecoder()
		if cs.systemPlayer != nil {
			_ = cs.systemPlayer.Close()
		}
		if cs.micPlayer != nil {
			_ = cs.micPlayer.Close()
		}
		cs.closeSignalingSync(time.Second)
		if peer != nil {
			_ = peer.Close()
		}
	}()
}

func (cs *controllerSession) releaseAll() {
	cs.inputMu.Lock()
	keys := make([]heldKey, 0, len(cs.heldKeys))
	for k := range cs.heldKeys {
		keys = append(keys, k)
	}
	cs.heldKeys = make(map[heldKey]bool)
	cs.suppressedShortcutKeys = make(map[uint32]bool)
	buttons := make([]string, 0, len(cs.heldButtons))
	for btn := range cs.heldButtons {
		buttons = append(buttons, btn)
	}
	cs.heldButtons = make(map[string]bool)
	cs.heldMouseButtonsCount.Store(0)
	cs.textKeys = make(map[uint32]bool)
	cs.pendingTextKey = nil
	cs.imeComposing = false
	x, y := cs.lastPointerX, cs.lastPointerY
	if x == 0 && y == 0 {
		x, y = 0.5, 0.5
	}
	cs.inputMu.Unlock()
	cs.cancelPendingPointerMove()
	for _, k := range keys {
		cs.sendInput(input.Event{Type: "key", Action: "up", Code: k.Code, Key: k.Key})
	}
	for _, btn := range buttons {
		cs.sendInput(input.Event{Type: "mouse", Action: "up", X: x, Y: y, Button: btn, Seq: cs.allocPointerSeq()})
	}
}

func mouseButton(button int) string {
	switch button {
	case 1:
		return "right"
	case 2:
		return "middle"
	default:
		return "left"
	}
}

func hasCommandMods(mods ui.Modifiers) bool { return mods&(ui.Ctrl|ui.Alt|ui.Super) != 0 }

func isTextKey(key ui.Key) bool {
	switch key {
	case ui.KeySpace, ui.KeyMinus, ui.KeyEqual, ui.KeyComma, ui.KeyPeriod, ui.KeySlash,
		ui.KeySemicolon, ui.KeyQuote, ui.KeyBracketLeft, ui.KeyBracketRight, ui.KeyBackslash, ui.KeyBackquote:
		return true
	}
	return (key >= ui.KeyA && key <= ui.KeyZ) || (key >= ui.Key0 && key <= ui.Key9)
}

func keyName(key ui.Key) string {
	switch key {
	case ui.KeyEnter:
		return "enter"
	case ui.KeyEscape:
		return "escape"
	case ui.KeyBackspace:
		return "backspace"
	case ui.KeyTab:
		return "tab"
	case ui.KeySpace:
		return "space"
	case ui.KeyDelete:
		return "delete"
	case ui.KeyInsert:
		return "insert"
	case ui.KeyHome:
		return "home"
	case ui.KeyEnd:
		return "end"
	case ui.KeyPageUp:
		return "pageup"
	case ui.KeyPageDown:
		return "pagedown"
	case ui.KeyLeft:
		return "left"
	case ui.KeyRight:
		return "right"
	case ui.KeyUp:
		return "up"
	case ui.KeyDown:
		return "down"
	case ui.KeyF1:
		return "f1"
	case ui.KeyF2:
		return "f2"
	case ui.KeyF3:
		return "f3"
	case ui.KeyF4:
		return "f4"
	case ui.KeyF5:
		return "f5"
	case ui.KeyF6:
		return "f6"
	case ui.KeyF7:
		return "f7"
	case ui.KeyF8:
		return "f8"
	case ui.KeyF9:
		return "f9"
	case ui.KeyF10:
		return "f10"
	case ui.KeyF11:
		return "f11"
	case ui.KeyF12:
		return "f12"
	case ui.KeyA:
		return "a"
	case ui.KeyB:
		return "b"
	case ui.KeyC:
		return "c"
	case ui.KeyD:
		return "d"
	case ui.KeyE:
		return "e"
	case ui.KeyF:
		return "f"
	case ui.KeyG:
		return "g"
	case ui.KeyH:
		return "h"
	case ui.KeyI:
		return "i"
	case ui.KeyJ:
		return "j"
	case ui.KeyK:
		return "k"
	case ui.KeyL:
		return "l"
	case ui.KeyM:
		return "m"
	case ui.KeyN:
		return "n"
	case ui.KeyO:
		return "o"
	case ui.KeyP:
		return "p"
	case ui.KeyQ:
		return "q"
	case ui.KeyR:
		return "r"
	case ui.KeyS:
		return "s"
	case ui.KeyT:
		return "t"
	case ui.KeyU:
		return "u"
	case ui.KeyV:
		return "v"
	case ui.KeyW:
		return "w"
	case ui.KeyX:
		return "x"
	case ui.KeyY:
		return "y"
	case ui.KeyZ:
		return "z"
	}
	return ""
}

func keyNameCode(key ui.Key) ui.KeyCode {
	switch key {
	case ui.KeyEnter:
		return ui.CodeEnter
	case ui.KeyEscape:
		return ui.CodeEscape
	case ui.KeyBackspace:
		return ui.CodeBackspace
	case ui.KeyTab:
		return ui.CodeTab
	case ui.KeySpace:
		return ui.CodeSpace
	case ui.KeyDelete:
		return ui.CodeDelete
	case ui.KeyInsert:
		return ui.CodeInsert
	case ui.KeyHome:
		return ui.CodeHome
	case ui.KeyEnd:
		return ui.CodeEnd
	case ui.KeyPageUp:
		return ui.CodePageUp
	case ui.KeyPageDown:
		return ui.CodePageDown
	case ui.KeyLeft:
		return ui.CodeArrowLeft
	case ui.KeyRight:
		return ui.CodeArrowRight
	case ui.KeyUp:
		return ui.CodeArrowUp
	case ui.KeyDown:
		return ui.CodeArrowDown
	case ui.KeyMinus:
		return ui.CodeMinus
	case ui.KeyEqual:
		return ui.CodeEqual
	case ui.KeyBracketLeft:
		return ui.CodeBracketLeft
	case ui.KeyBracketRight:
		return ui.CodeBracketRight
	case ui.KeyBackslash:
		return ui.CodeBackslash
	case ui.KeySemicolon:
		return ui.CodeSemicolon
	case ui.KeyQuote:
		return ui.CodeQuote
	case ui.KeyBackquote:
		return ui.CodeBackquote
	case ui.KeyComma:
		return ui.CodeComma
	case ui.KeyPeriod:
		return ui.CodePeriod
	case ui.KeySlash:
		return ui.CodeSlash
	case ui.KeyContextMenu:
		return ui.CodeContextMenu
	case ui.KeyF1:
		return ui.CodeF1
	case ui.KeyF2:
		return ui.CodeF2
	case ui.KeyF3:
		return ui.CodeF3
	case ui.KeyF4:
		return ui.CodeF4
	case ui.KeyF5:
		return ui.CodeF5
	case ui.KeyF6:
		return ui.CodeF6
	case ui.KeyF7:
		return ui.CodeF7
	case ui.KeyF8:
		return ui.CodeF8
	case ui.KeyF9:
		return ui.CodeF9
	case ui.KeyF10:
		return ui.CodeF10
	case ui.KeyF11:
		return ui.CodeF11
	case ui.KeyF12:
		return ui.CodeF12
	case ui.Key0:
		return ui.CodeDigit0
	case ui.Key1:
		return ui.CodeDigit1
	case ui.Key2:
		return ui.CodeDigit2
	case ui.Key3:
		return ui.CodeDigit3
	case ui.Key4:
		return ui.CodeDigit4
	case ui.Key5:
		return ui.CodeDigit5
	case ui.Key6:
		return ui.CodeDigit6
	case ui.Key7:
		return ui.CodeDigit7
	case ui.Key8:
		return ui.CodeDigit8
	case ui.Key9:
		return ui.CodeDigit9
	case ui.KeyA:
		return ui.CodeKeyA
	case ui.KeyB:
		return ui.CodeKeyB
	case ui.KeyC:
		return ui.CodeKeyC
	case ui.KeyD:
		return ui.CodeKeyD
	case ui.KeyE:
		return ui.CodeKeyE
	case ui.KeyF:
		return ui.CodeKeyF
	case ui.KeyG:
		return ui.CodeKeyG
	case ui.KeyH:
		return ui.CodeKeyH
	case ui.KeyI:
		return ui.CodeKeyI
	case ui.KeyJ:
		return ui.CodeKeyJ
	case ui.KeyK:
		return ui.CodeKeyK
	case ui.KeyL:
		return ui.CodeKeyL
	case ui.KeyM:
		return ui.CodeKeyM
	case ui.KeyN:
		return ui.CodeKeyN
	case ui.KeyO:
		return ui.CodeKeyO
	case ui.KeyP:
		return ui.CodeKeyP
	case ui.KeyQ:
		return ui.CodeKeyQ
	case ui.KeyR:
		return ui.CodeKeyR
	case ui.KeyS:
		return ui.CodeKeyS
	case ui.KeyT:
		return ui.CodeKeyT
	case ui.KeyU:
		return ui.CodeKeyU
	case ui.KeyV:
		return ui.CodeKeyV
	case ui.KeyW:
		return ui.CodeKeyW
	case ui.KeyX:
		return ui.CodeKeyX
	case ui.KeyY:
		return ui.CodeKeyY
	case ui.KeyZ:
		return ui.CodeKeyZ
	}
	return ui.CodeUnknown
}

func osHostname() (string, error) {
	return os.Hostname()
}

func (cs *controllerSession) onLocalICECandidate(candidate *webrtc.ICECandidate) {
	if candidate == nil {
		return
	}
	init := session.PrioritizeICECandidateInit(candidate.ToJSON())
	cs.mu.Lock()
	switch candidate.Typ {
	case webrtc.ICECandidateTypeHost:
		cs.localHostCands++
	case webrtc.ICECandidateTypeSrflx:
		cs.localSrflxCands++
	}
	if session.IsGlobalIPv6CandidateSDP(init.Candidate) {
		cs.localIPv6Cands++
	}
	cs.mu.Unlock()
	log.Printf("session %s local ICE candidate: type=%s protocol=%s addr=%s:%d", cs.id, candidate.Typ, candidate.Protocol, candidate.Address, candidate.Port)
	cs.enqueueLocalICE(init)
}

func (cs *controllerSession) onExtraICECandidate(init webrtc.ICECandidateInit) {
	init = session.PrioritizeICECandidateInit(init)
	typ, proto, addr := session.SummarizeICECandidate(init.Candidate)
	if typ == "srflx" {
		cs.mu.Lock()
		cs.localSrflxCands++
		cs.mu.Unlock()
	}
	log.Printf("session %s extra ICE candidate: type=%s protocol=%s addr=%s", cs.id, typ, proto, addr)
	cs.enqueueLocalICE(init)
}

func (cs *controllerSession) enqueueLocalICE(init webrtc.ICECandidateInit) {
	cs.mu.Lock()
	if !cs.localICEReady {
		cs.pendingLocalICE = append(cs.pendingLocalICE, init)
		cs.mu.Unlock()
		return
	}
	cs.mu.Unlock()
	cs.sendICECandidate(init)
}

func (cs *controllerSession) markLocalICEReady() {
	cs.mu.Lock()
	if cs.localICEReady {
		cs.mu.Unlock()
		return
	}
	cs.localICEReady = true
	pending := append([]webrtc.ICECandidateInit(nil), cs.pendingLocalICE...)
	cs.pendingLocalICE = nil
	cs.mu.Unlock()
	session.SortICECandidatesIPv6First(pending)
	for _, candidate := range pending {
		cs.sendICECandidate(candidate)
	}
}

func (cs *controllerSession) sendICECandidate(candidate webrtc.ICECandidateInit) {
	payload := protocol.ICEPayload{Candidate: candidate.Candidate}
	if candidate.SDPMid != nil {
		payload.SDPMid = *candidate.SDPMid
	}
	if candidate.SDPMLineIndex != nil {
		payload.SDPMLineIndex = *candidate.SDPMLineIndex
	}
	_ = cs.sendSignal(protocol.TypeSignalICE, payload)
}
