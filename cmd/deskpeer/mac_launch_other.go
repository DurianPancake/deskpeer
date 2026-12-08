//go:build !darwin

package main

func relaunchMacAppFromFinder() (bool, error) {
	return false, nil
}

func macLaunchServicesRelaunchRequested() bool {
	return false
}

func macBundleIdentifier() string {
	return ""
}
