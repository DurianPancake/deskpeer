//go:build darwin

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"syngnat.top/deskpeer/internal/permission"
)

const macRelaunchFlag = "--deskpeer-launchservices-relaunch"

func macAppBundleFromExecutable(executable string) string {
	if strings.TrimSpace(executable) == "" {
		return ""
	}
	dir := filepath.Dir(filepath.Clean(executable))
	for {
		if strings.HasSuffix(strings.ToLower(dir), ".app") {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// macBundleIdentifier resolves the identifier of the app bundle this process
// runs from. CFBundleGetMainBundle needs cgo and the shipped desktop app links
// without cgo, so the Info.plist next to the executable is the primary source:
// without it a build without cgo reports no identity at all and a normal launch
// is misread as a terminal launch.
func macBundleIdentifier() string {
	if identifier := macInfoPlistBundleIdentifier(); identifier != "" {
		return identifier
	}
	return permission.BundleIdentifier()
}

func macInfoPlistBundleIdentifier() string {
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	return macBundleIdentifierFor(executable)
}

func macBundleIdentifierFor(executable string) string {
	bundle := macAppBundleFromExecutable(executable)
	if bundle == "" {
		return ""
	}
	path := filepath.Join(bundle, "Contents", "Info.plist")
	if data, err := os.ReadFile(path); err == nil {
		if identifier := plistStringValue(data, "CFBundleIdentifier"); identifier != "" {
			return identifier
		}
	}
	return plistStringValueFromTool(path, "CFBundleIdentifier")
}

func relaunchMacAppFromFinder() (bool, error) {
	executable, err := os.Executable()
	if err != nil {
		return false, err
	}
	bundle := macAppBundleFromExecutable(executable)
	if bundle == "" {
		return false, errors.New("DeskPeer is not running from a macOS app bundle")
	}
	args := []string{"-n", bundle, "--args"}
	for _, arg := range os.Args[1:] {
		if arg != macRelaunchFlag {
			args = append(args, arg)
		}
	}
	args = append(args, macRelaunchFlag)
	if err := exec.Command("/usr/bin/open", args...).Run(); err != nil {
		return false, err
	}
	return true, nil
}

func macLaunchServicesRelaunchRequested() bool {
	for _, arg := range os.Args[1:] {
		if arg == macRelaunchFlag {
			return true
		}
	}
	return false
}
