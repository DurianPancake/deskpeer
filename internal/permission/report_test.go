package permission

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestWriteAndReadReport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "permission-status.json")
	want := Report{
		Platform:        "darwin",
		Arch:            "arm64",
		BundleID:        "top.syngnat.deskpeer.agent",
		ParentBundleID:  "top.syngnat.deskpeer",
		CheckedAt:       time.Unix(1_800_000_000, 0).UTC(),
		ScreenRecording: StatusGranted,
		Accessibility:   StatusDenied,
		Microphone:      StatusNotDetermined,
		CaptureOK:       true,
		CaptureWidth:    2560,
		CaptureHeight:   1440,
	}
	if err := WriteReport(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %o, want 600", info.Mode().Perm())
	}
	got, err := ReadReport(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.ScreenRecording != want.ScreenRecording || got.Accessibility != want.Accessibility || got.CaptureWidth != want.CaptureWidth {
		t.Fatalf("report = %#v, want %#v", got, want)
	}
	if got.ParentBundleID != want.ParentBundleID {
		t.Fatalf("parent bundle id = %q, want %q", got.ParentBundleID, want.ParentBundleID)
	}
}

func TestDefaultStatusPathUsesEnvironment(t *testing.T) {
	path := filepath.Join(t.TempDir(), "status.json")
	t.Setenv("DESKPEER_PERMISSION_STATUS_PATH", path)
	if got := StatusPath(); got != path {
		t.Fatalf("StatusPath() = %q, want %q", got, path)
	}
}
