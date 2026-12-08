package main

import (
	"path/filepath"
	"reflect"
	"testing"

	"syngnat.top/deskpeer/internal/permission"
)

func TestPermissionDoctorArgsDisablePointerProbe(t *testing.T) {
	path := filepath.Join("tmp", "permission.json")
	want := []string{
		"doctor", "--request", "--repair", "--json",
		"--capture=true", "--input=false", "--write-status", path,
	}
	if got := permissionDoctorArgs(true, path); !reflect.DeepEqual(got, want) {
		t.Fatalf("args = %#v, want %#v", got, want)
	}
	check := permissionDoctorArgs(false, path)
	if len(check) != 6 || check[0] != "doctor" || check[1] == "--repair" || check[3] != "--input=false" {
		t.Fatalf("check args = %#v", check)
	}
}

func TestMacPermissionStatusPrefersActualProbeResult(t *testing.T) {
	tests := []struct {
		name   string
		report permission.Report
		screen permission.Status
		input  permission.Status
		ready  bool
	}{
		{
			name: "capture and input succeeded",
			report: permission.Report{
				ScreenRecording: permission.StatusDenied,
				Accessibility:   permission.StatusDenied,
				CaptureOK:       true,
				InputOK:         true,
			},
			screen: permission.StatusGranted,
			input:  permission.StatusGranted,
			ready:  true,
		},
		{
			name: "actual capture and input failed",
			report: permission.Report{
				ScreenRecording: permission.StatusGranted,
				Accessibility:   permission.StatusGranted,
				CaptureError:    "cannot capture display",
				InputError:      "macOS Accessibility permission is required",
			},
			screen: permission.StatusDenied,
			input:  permission.StatusDenied,
		},
		{
			name: "preflight-only report",
			report: permission.Report{
				ScreenRecording: permission.StatusGranted,
				Accessibility:   permission.StatusDenied,
			},
			screen: permission.StatusGranted,
			input:  permission.StatusDenied,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := macScreenStatus(test.report); got != test.screen {
				t.Fatalf("screen status = %s, want %s", got, test.screen)
			}
			if got := macInputStatus(test.report); got != test.input {
				t.Fatalf("input status = %s, want %s", got, test.input)
			}
			if got := macPermissionReportReady(test.report); got != test.ready {
				t.Fatalf("ready = %t, want %t", got, test.ready)
			}
		})
	}
}

func TestMacTerminalLaunchHost(t *testing.T) {
	tests := []struct {
		name       string
		bundleID   string
		cfBundleID string
		term       string
		want       string
	}{
		{name: "launch services", bundleID: "top.syngnat.deskpeer", cfBundleID: "top.syngnat.deskpeer", term: "Tabby", want: ""},
		{name: "terminal host bundle", bundleID: "top.syngnat.deskpeer.dev", cfBundleID: "org.tabby", want: "org.tabby"},
		{name: "terminal program only", bundleID: "top.syngnat.deskpeer.dev", term: "Tabby", want: "Tabby"},
		{name: "finder launch", bundleID: "top.syngnat.deskpeer"},
		// A build without cgo cannot read its own bundle identifier. LaunchServices
		// still sets __CFBundleIdentifier for any launch, so it must not be read as
		// a terminal host without a terminal program to back it up.
		{name: "cgo-less app launched by launch services", cfBundleID: "top.syngnat.deskpeer"},
		{name: "cgo-less app launched from a terminal", cfBundleID: "org.tabby", term: "Tabby", want: "Tabby"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := macTerminalLaunchHost(test.bundleID, test.cfBundleID, test.term); got != test.want {
				t.Fatalf("host = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMacPermissionsNotReadyWhenLaunchedFromTerminal(t *testing.T) {
	a := &app{
		macLaunchHost:        "org.tabby",
		macPermissionsLoaded: true,
		macPermissions: permission.Report{
			ScreenRecording: permission.StatusGranted,
			Accessibility:   permission.StatusGranted,
			CaptureOK:       true,
			InputOK:         true,
		},
	}
	if a.macPermissionsReady() {
		t.Fatal("terminal-launched app reported permissions as ready")
	}
}

func TestShouldRelaunchMacAppFromFinder(t *testing.T) {
	tests := []struct {
		name              string
		launchHost        string
		isDev             bool
		alreadyRelaunched bool
		relaunchEnv       string
		want              bool
	}{
		{name: "packaged terminal launch", launchHost: "org.tabby", isDev: false, want: true},
		{name: "mygo dev stays attached for logs and hot reload", launchHost: "org.tabby", isDev: true, want: false},
		{name: "mygo dev opt-in relaunch 1", launchHost: "org.tabby", isDev: true, relaunchEnv: "1", want: true},
		{name: "mygo dev opt-in relaunch true", launchHost: "org.tabby", isDev: true, relaunchEnv: " true ", want: true},
		{name: "mygo dev explicit off", launchHost: "org.tabby", isDev: true, relaunchEnv: "0", want: false},
		{name: "already relaunched", launchHost: "org.tabby", isDev: false, alreadyRelaunched: true, want: false},
		{name: "finder launch", launchHost: "", isDev: false, want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := shouldRelaunchMacAppFromFinder(test.launchHost, test.isDev, test.alreadyRelaunched, test.relaunchEnv)
			if got != test.want {
				t.Fatalf("shouldRelaunchMacAppFromFinder() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestMissingMacSettingsTarget(t *testing.T) {
	baseGranted := permission.Report{
		ScreenRecording: permission.StatusGranted,
		Accessibility:   permission.StatusGranted,
		InputMonitoring: permission.StatusGranted,
		FullDiskAccess:  permission.StatusGranted,
		CaptureOK:       true,
		InputOK:         true,
	}

	if kind, _ := missingMacSettingsTarget(baseGranted); kind != "" {
		t.Fatalf("all granted returned %q, want empty", kind)
	}

	tests := []struct {
		name     string
		mutate   func(*permission.Report)
		wantKind permission.Kind
	}{
		{
			name: "missing screen recording first",
			mutate: func(r *permission.Report) {
				r.CaptureOK = false
				r.ScreenRecording = permission.StatusDenied
			},
			wantKind: permission.KindScreenRecording,
		},
		{
			name: "missing accessibility second",
			mutate: func(r *permission.Report) {
				r.InputOK = false
				r.Accessibility = permission.StatusDenied
			},
			wantKind: permission.KindAccessibility,
		},
		{
			name: "missing input monitoring third",
			mutate: func(r *permission.Report) {
				r.InputMonitoring = permission.StatusDenied
			},
			wantKind: permission.KindInputMonitoring,
		},
		{
			name: "missing full disk access fourth",
			mutate: func(r *permission.Report) {
				r.FullDiskAccess = permission.StatusDenied
			},
			wantKind: permission.KindFullDiskAccess,
		},
		{
			name: "unknown full disk access still opens settings",
			mutate: func(r *permission.Report) {
				r.FullDiskAccess = permission.StatusUnknown
			},
			wantKind: permission.KindFullDiskAccess,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := baseGranted
			tc.mutate(&r)
			kind, msg := missingMacSettingsTarget(r)
			if kind != tc.wantKind || msg == "" {
				t.Fatalf("missingMacSettingsTarget() = (%q, %q), want (%q, non-empty)", kind, msg, tc.wantKind)
			}
		})
	}
}

func TestPermissionReportForThisApp(t *testing.T) {
	tests := []struct {
		name   string
		report permission.Report
		ownID  string
		want   bool
	}{
		{name: "report without measuring context", report: permission.Report{}, ownID: "top.syngnat.deskpeer", want: false},
		{
			name:   "measured by this app",
			report: permission.Report{ParentBundleID: "top.syngnat.deskpeer"},
			ownID:  "top.syngnat.deskpeer",
			want:   true,
		},
		{
			// A doctor run from a terminal inherits that terminal's TCC grants,
			// so its report says nothing about DeskPeer.
			name:   "measured from a terminal",
			report: permission.Report{ParentBundleID: "com.apple.Terminal"},
			ownID:  "top.syngnat.deskpeer",
			want:   false,
		},
		{
			name:   "no bundle identity to compare",
			report: permission.Report{ParentBundleID: "top.syngnat.deskpeer"},
			ownID:  "",
			want:   false,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := permissionReportForThisApp(test.report, test.ownID); got != test.want {
				t.Fatalf("permissionReportForThisApp() = %t, want %t", got, test.want)
			}
		})
	}
}
