package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/permission"
)

func (a *app) loadMacPermissionReport() {
	if runtime.GOOS != "darwin" {
		return
	}
	staleWarning := staleDevMacAgentWarning()
	report, err := permission.ReadReport(permission.StatusPath())
	if err != nil {
		if !os.IsNotExist(err) {
			a.update(func() {
				a.macPermissionsErr = err.Error()
			})
		} else if staleWarning != "" {
			a.update(func() {
				a.macPermissionsErr = tr(staleWarning)
			})
		}
		return
	}
	if !permissionReportForThisApp(report, macBundleIdentifier()) {
		// The cached report was measured under another TCC responsible process
		// (a terminal-launched diagnostic, say), so it says nothing about this
		// app. Leave it out and let the permissions page probe again.
		return
	}
	a.update(func() {
		a.macPermissions = report
		a.macPermissionsErr = ""
		if staleWarning != "" {
			a.macPermissionsErr = tr(staleWarning)
		}
		a.macPermissionsLoaded = true
	})
}

// permissionReportForThisApp reports whether report describes the TCC identity
// this app runs with. macOS grants screen, accessibility and input access to the
// responsible process, so a probe run from anywhere else measures that process
// (a terminal's grants, for example) instead of this app's own state.
func permissionReportForThisApp(report permission.Report, ownBundleID string) bool {
	measured := strings.TrimSpace(report.ParentBundleID)
	own := strings.TrimSpace(ownBundleID)
	if measured == "" || own == "" {
		// A report without a measuring context cannot be attributed to this app
		// (that is how a terminal-run diagnostic ends up on the panel), so it is
		// shown as unknown until the page probes again.
		return false
	}
	return measured == own
}

var openMacPermissionSettings = permission.OpenSettings

func missingMacSettingsTarget(report permission.Report) (permission.Kind, string) {
	if macScreenStatus(report) != permission.StatusGranted {
		return permission.KindScreenRecording, "Opened Screen Recording settings. Enable DeskPeer, then click Check again."
	}
	if macInputStatus(report) != permission.StatusGranted {
		return permission.KindAccessibility, "Opened Accessibility settings. Enable DeskPeer, then click Check again."
	}
	if report.InputMonitoring != permission.StatusGranted {
		return permission.KindInputMonitoring, "Opened Input Monitoring settings. Enable DeskPeer, then click Check again."
	}
	if report.FullDiskAccess != permission.StatusGranted {
		return permission.KindFullDiskAccess, "macOS has no system popup for Full Disk Access. Opened System Settings so you can enable DeskPeer manually."
	}
	return "", ""
}

// macPermissionProbeMinInterval keeps opening the permissions page from spawning
// one probe per visit while the last result is still fresh.
const macPermissionProbeMinInterval = 15 * time.Second

func (a *app) checkMacPermissions(request bool) {
	if runtime.GOOS != "darwin" || a.macPermissionsBusy {
		return
	}
	if !request && time.Since(a.macPermissionProbeAt) < macPermissionProbeMinInterval {
		return
	}
	if a.macLaunchHost != "" {
		a.macPermissionsErr = tr("Relaunch DeskPeer from Finder before checking macOS permissions.")
		return
	}
	executable, err := managedAgentExecutable()
	if err != nil {
		a.macPermissionsErr = err.Error()
		return
	}
	probePath, err := newPermissionProbePath()
	if err != nil {
		a.macPermissionsErr = err.Error()
		return
	}
	a.macPermissionsBusy = true
	a.macPermissionsErr = ""
	a.macPermissionProbeAt = time.Now()
	go func() {
		defer os.Remove(probePath)
		timeout := 10 * time.Second
		if request {
			timeout = 60 * time.Second
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		args := permissionDoctorArgs(request, probePath)
		command := exec.CommandContext(ctx, executable, args...)
		command.Env = append(os.Environ(), "DESKPEER_PARENT_BUNDLE_ID="+macBundleIdentifier())
		output, commandErr := command.CombinedOutput()
		report, reportErr := permission.ReadReport(probePath)
		message := ""
		if reportErr != nil {
			message = strings.TrimSpace(string(output))
			if message == "" && commandErr != nil {
				message = commandErr.Error()
			}
			if message == "" {
				message = reportErr.Error()
			}
		}
		a.update(func() {
			a.macPermissionsBusy = false
			staleWarning := staleDevMacAgentWarning()
			if reportErr == nil {
				a.macPermissions = report
				a.macPermissionsLoaded = true
				a.macPermissionsErr = ""
				if staleWarning != "" {
					a.macPermissionsErr = tr(staleWarning)
				}
				_ = permission.WriteReport(permission.StatusPath(), report)
				if request {
					if kind, hint := missingMacSettingsTarget(report); kind != "" {
						_ = openMacPermissionSettings(kind)
						a.showToast(tr(hint), badgeAccent)
					}
				}
				return
			}
			a.macPermissionsErr = message
		})
		if reportErr == nil && macPermissionReportReady(report) {
			a.update(func() {
				a.restartManagedAgent()
			})
		}
	}()
}

func permissionDoctorArgs(request bool, statusPath string) []string {
	args := []string{"doctor", "--json", "--capture=true", "--input=false", "--write-status", statusPath}
	if request {
		args = []string{"doctor", "--request", "--repair", "--json", "--capture=true", "--input=false", "--write-status", statusPath}
	}
	return args
}

func newPermissionProbePath() (string, error) {
	statusPath := permission.StatusPath()
	if statusPath == "" {
		return "", fmt.Errorf("macOS permission report path is unavailable")
	}
	dir := filepath.Dir(statusPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create permission report directory: %w", err)
	}
	file, err := os.CreateTemp(dir, ".permission-probe-*.json")
	if err != nil {
		return "", fmt.Errorf("create permission probe: %w", err)
	}
	path := file.Name()
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close permission probe: %w", err)
	}
	if err := os.Remove(path); err != nil {
		return "", fmt.Errorf("prepare permission probe: %w", err)
	}
	return path, nil
}

func macPermissionStatusLabel(status permission.Status) string {
	switch status {
	case permission.StatusGranted:
		return "Granted"
	case permission.StatusDenied:
		return "Not granted"
	case permission.StatusNotDetermined:
		return "Not requested"
	case permission.StatusRestricted:
		return "Restricted"
	case permission.StatusUnsupported:
		return "Unavailable"
	default:
		return "Unknown"
	}
}

func (a *app) macPermissionsReady() bool {
	return a.macLaunchHost == "" &&
		a.macPermissionsLoaded &&
		macPermissionReportReady(a.macPermissions)
}

func (a *app) macScreenStatus() permission.Status {
	return macScreenStatus(a.macPermissions)
}

func (a *app) macInputStatus() permission.Status {
	return macInputStatus(a.macPermissions)
}

func macPermissionReportReady(report permission.Report) bool {
	return macScreenStatus(report) == permission.StatusGranted &&
		macInputStatus(report) == permission.StatusGranted
}

func macScreenStatus(report permission.Report) permission.Status {
	if report.CaptureOK || strings.TrimSpace(report.CaptureError) != "" {
		if report.CaptureOK {
			return permission.StatusGranted
		}
		return permission.StatusDenied
	}
	return report.ScreenRecording
}

func macInputStatus(report permission.Report) permission.Status {
	if report.InputOK || strings.TrimSpace(report.InputError) != "" {
		if report.InputOK {
			return permission.StatusGranted
		}
		return permission.StatusDenied
	}
	return report.Accessibility
}

func macTerminalLaunchHost(bundleID, cfBundleID, termProgram string) string {
	host := strings.TrimSpace(cfBundleID)
	current := strings.TrimSpace(bundleID)
	if host != "" && current != "" {
		if host == current {
			return ""
		}
		return host
	}
	// Without our own identifier we cannot compare hosts, and LaunchServices
	// sets __CFBundleIdentifier for every launch, including Finder's. A
	// terminal program is then the only positive evidence of a terminal
	// launch; assuming one would leave the permissions panel disabled on a
	// normal launch.
	return strings.TrimSpace(termProgram)
}

func shouldRelaunchMacAppFromFinder(launchHost string, isDev, alreadyRelaunched bool, relaunchEnv string) bool {
	if strings.TrimSpace(launchHost) == "" || alreadyRelaunched {
		return false
	}
	if !isDev {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(relaunchEnv)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
