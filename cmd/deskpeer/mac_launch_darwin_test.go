//go:build darwin

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacAppBundleFromExecutable(t *testing.T) {
	tests := []struct {
		name       string
		executable string
		want       string
	}{
		{
			name:       "development app",
			executable: "/tmp/DeskPeer Dev.app/Contents/MacOS/DeskPeer Dev",
			want:       "/tmp/DeskPeer Dev.app",
		},
		{
			name:       "release app",
			executable: "/Applications/DeskPeer.app/Contents/MacOS/DeskPeer",
			want:       "/Applications/DeskPeer.app",
		},
		{
			name:       "raw executable",
			executable: "/tmp/deskpeer",
			want:       "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := macAppBundleFromExecutable(test.executable); got != test.want {
				t.Fatalf("bundle = %q, want %q", got, test.want)
			}
		})
	}
}

func TestMacBundleIdentifierFor(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "DeskPeer.app")
	contents := filepath.Join(app, "Contents")
	if err := os.MkdirAll(contents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(contents, "Info.plist"), []byte(sampleInfoPlist), 0o644); err != nil {
		t.Fatal(err)
	}
	executable := filepath.Join(contents, "MacOS", "DeskPeer")
	if got := macBundleIdentifierFor(executable); got != "top.syngnat.deskpeer" {
		t.Fatalf("identifier = %q, want top.syngnat.deskpeer", got)
	}

	if got := macBundleIdentifierFor(filepath.Join(root, "deskpeer")); got != "" {
		t.Fatalf("identifier outside a bundle = %q, want empty", got)
	}
	if got := macBundleIdentifierFor(filepath.Join(root, "Missing.app", "Contents", "MacOS", "DeskPeer")); got != "" {
		t.Fatalf("identifier for a bundle without Info.plist = %q, want empty", got)
	}
}
