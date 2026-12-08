//go:build darwin

package permission

import (
	"os/exec"
)

// systemSettingsURL is the System Settings deep link for kind. Opening it needs
// no cgo, so both the cgo and the cgo-less builds of the desktop app can send
// the user to the right pane.
func systemSettingsURL(kind Kind) string {
	switch kind {
	case KindScreenRecording:
		return "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture"
	case KindAccessibility:
		return "x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"
	case KindMicrophone:
		return "x-apple.systempreferences:com.apple.preference.security?Privacy_Microphone"
	case KindInputMonitoring:
		return "x-apple.systempreferences:com.apple.preference.security?Privacy_ListenEvent"
	case KindFullDiskAccess:
		return "x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles"
	default:
		return ""
	}
}

func openSystemSettings(kind Kind) error {
	url := systemSettingsURL(kind)
	if url == "" {
		return ErrSettingsUnavailable
	}
	cmd := exec.Command("open", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
