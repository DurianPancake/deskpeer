package permission

import (
	"errors"
	"os"
	"strings"
	"time"
)

type Status string

const (
	StatusUnknown       Status = "unknown"
	StatusGranted       Status = "granted"
	StatusDenied        Status = "denied"
	StatusNotDetermined Status = "not_determined"
	StatusRestricted    Status = "restricted"
	StatusUnsupported   Status = "unsupported"
)

type Kind string

const (
	KindScreenRecording Kind = "screen_recording"
	KindAccessibility   Kind = "accessibility"
	KindMicrophone      Kind = "microphone"
	KindInputMonitoring Kind = "input_monitoring"
	KindFullDiskAccess  Kind = "full_disk_access"
)

type Snapshot struct {
	ScreenRecording Status
	Accessibility   Status
	Microphone      Status
	InputMonitoring Status
	FullDiskAccess  Status
}

func (s Snapshot) Ready() bool {
	return s.ScreenRecording == StatusGranted && s.Accessibility == StatusGranted
}

type Report struct {
	Platform string `json:"platform"`
	Arch     string `json:"arch"`
	BundleID string `json:"bundle_id,omitempty"`
	// ParentBundleID is the app that asked for the probe. macOS grants TCC
	// access to the responsible process, so a report measured from another
	// context (a diagnostic run from a terminal, say) describes that context
	// and must not be shown as this app's permission state.
	ParentBundleID  string    `json:"parent_bundle_id,omitempty"`
	CheckedAt       time.Time `json:"checked_at"`
	ScreenRecording Status    `json:"screen_recording"`
	Accessibility   Status    `json:"accessibility"`
	Microphone      Status    `json:"microphone"`
	InputMonitoring Status    `json:"input_monitoring,omitempty"`
	FullDiskAccess  Status    `json:"full_disk_access,omitempty"`
	MonitorCount    int       `json:"monitor_count,omitempty"`
	CaptureOK       bool      `json:"capture_ok"`
	CaptureWidth    int       `json:"capture_width,omitempty"`
	CaptureHeight   int       `json:"capture_height,omitempty"`
	CaptureError    string    `json:"capture_error,omitempty"`
	InputOK         bool      `json:"input_ok"`
	InputError      string    `json:"input_error,omitempty"`
	FFmpeg          string    `json:"ffmpeg,omitempty"`
	FFmpegError     string    `json:"ffmpeg_error,omitempty"`
	VideoEncoders   string    `json:"video_encoders,omitempty"`
	RepairError     string    `json:"repair_error,omitempty"`
}

func NewReport(snapshot Snapshot) Report {
	return Report{
		Platform:        platformName(),
		Arch:            archName(),
		BundleID:        bundleIdentifier(),
		CheckedAt:       time.Now(),
		ScreenRecording: snapshot.ScreenRecording,
		Accessibility:   snapshot.Accessibility,
		Microphone:      snapshot.Microphone,
		InputMonitoring: snapshot.InputMonitoring,
		FullDiskAccess:  snapshot.FullDiskAccess,
	}
}

func (r Report) NeedsAttention() bool {
	return r.ScreenRecording != StatusGranted ||
		r.Accessibility != StatusGranted ||
		r.Microphone == StatusDenied ||
		r.Microphone == StatusRestricted
}

func StatusPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_PERMISSION_STATUS_PATH")); path != "" {
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return dir + string(os.PathSeparator) + "DeskPeer" + string(os.PathSeparator) + "permission-status.json"
}

func OpenSettings(kind Kind) error {
	return openSettings(kind)
}

func BundleIdentifier() string {
	return bundleIdentifier()
}

var ErrSettingsUnavailable = errors.New("system settings are unavailable on this platform")
var ErrPermissionRepairUnavailable = errors.New("this process has no macOS bundle identifier for permission repair")

type RepairError struct {
	Kind   Kind
	Output string
	Err    error
}

func (e *RepairError) Error() string {
	return "reset " + string(e.Kind) + " access: " + e.Output + ": " + e.Err.Error()
}

func (e *RepairError) Unwrap() error {
	return e.Err
}
