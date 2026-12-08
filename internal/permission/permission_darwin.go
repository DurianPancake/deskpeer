//go:build darwin && cgo

package permission

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework ApplicationServices -framework CoreGraphics -framework AVFoundation -framework Foundation
#include <ApplicationServices/ApplicationServices.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CFBundle.h>
#include <CoreFoundation/CoreFoundation.h>
#import <AVFoundation/AVFoundation.h>
#import <Foundation/Foundation.h>
#include <dispatch/dispatch.h>
#include <stdlib.h>

static int deskpeer_input_monitoring_status(void) {
	if (__builtin_available(macOS 10.15, *)) {
		return CGPreflightListenEventAccess() ? 1 : 2;
	}
	return 1;
}

static int deskpeer_request_input_monitoring(void) {
	if (__builtin_available(macOS 10.15, *)) {
		return CGRequestListenEventAccess() ? 1 : 0;
	}
	return 1;
}

@interface DeskPeerMicGrant : NSObject
@property (atomic) int granted;
@end

@implementation DeskPeerMicGrant
@end

static int deskpeer_screen_recording_status(void) {
	return CGPreflightScreenCaptureAccess() ? 1 : 0;
}

static int deskpeer_request_screen_recording(void) {
	return CGRequestScreenCaptureAccess() ? 1 : 0;
}

static char *deskpeer_bundle_identifier(void) {
	CFBundleRef bundle = CFBundleGetMainBundle();
	if (bundle == NULL) {
		return NULL;
	}
	CFStringRef identifier = CFBundleGetIdentifier(bundle);
	if (identifier == NULL) {
		return NULL;
	}
	CFIndex capacity = CFStringGetMaximumSizeForEncoding(CFStringGetLength(identifier), kCFStringEncodingUTF8) + 1;
	if (capacity <= 1) {
		return NULL;
	}
	char *buffer = malloc((size_t)capacity);
	if (buffer == NULL) {
		return NULL;
	}
	if (!CFStringGetCString(identifier, buffer, capacity, kCFStringEncodingUTF8)) {
		free(buffer);
		return NULL;
	}
	return buffer;
}

static int deskpeer_accessibility_status(void) {
	return AXIsProcessTrusted() ? 1 : 0;
}

static int deskpeer_request_accessibility(void) {
	CFStringRef keys[] = { kAXTrustedCheckOptionPrompt };
	CFBooleanRef values[] = { kCFBooleanTrue };
	CFDictionaryRef options = CFDictionaryCreate(
		NULL,
		(const void **)keys,
		(const void **)values,
		1,
		&kCFTypeDictionaryKeyCallBacks,
		&kCFTypeDictionaryValueCallBacks);
	if (options == NULL) {
		return 0;
	}
	Boolean trusted = AXIsProcessTrustedWithOptions(options);
	CFRelease(options);
	return trusted ? 1 : 0;
}

static int deskpeer_microphone_status(void) {
	switch ([AVCaptureDevice authorizationStatusForMediaType:AVMediaTypeAudio]) {
	case AVAuthorizationStatusAuthorized:
		return 1;
	case AVAuthorizationStatusDenied:
		return 2;
	case AVAuthorizationStatusRestricted:
		return 3;
	case AVAuthorizationStatusNotDetermined:
		return 0;
	default:
		return -1;
	}
}

static int deskpeer_request_microphone(void) {
	DeskPeerMicGrant *state = [[DeskPeerMicGrant alloc] init];
	dispatch_semaphore_t semaphore = dispatch_semaphore_create(0);
	[AVCaptureDevice requestAccessForMediaType:AVMediaTypeAudio completionHandler:^(BOOL allowed) {
		state.granted = allowed ? 1 : 0;
		dispatch_semaphore_signal(semaphore);
	}];
	long timedOut = dispatch_semaphore_wait(semaphore, dispatch_time(DISPATCH_TIME_NOW, 30 * NSEC_PER_SEC));
	if (timedOut != 0) {
		return 0;
	}
	return state.granted;
}
*/
import "C"

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

func Check() Snapshot {
	return Snapshot{
		ScreenRecording: screenRecordingStatus(),
		Accessibility:   accessibilityStatus(),
		Microphone:      microphoneStatus(),
		InputMonitoring: inputMonitoringStatus(),
		FullDiskAccess:  fullDiskAccessStatus(),
	}
}

func inputMonitoringStatus() Status {
	switch C.deskpeer_input_monitoring_status() {
	case 1:
		return StatusGranted
	case 2:
		return StatusDenied
	case 0:
		return StatusNotDetermined
	default:
		return StatusUnknown
	}
}

type fullDiskProbe struct {
	path  string
	isDir bool
}

func defaultFullDiskProbes(home string) []fullDiskProbe {
	probes := []fullDiskProbe{
		{path: filepath.Join("/Library", "Application Support", "com.apple.TCC", "TCC.db"), isDir: false},
	}
	if home != "" {
		probes = append(probes,
			fullDiskProbe{path: filepath.Join(home, "Library", "Application Support", "com.apple.TCC", "TCC.db"), isDir: false},
			fullDiskProbe{path: filepath.Join(home, "Library", "Safari"), isDir: true},
			fullDiskProbe{path: filepath.Join(home, "Library", "Mail"), isDir: true},
		)
	}
	return probes
}

func probeFullDiskAccess(probes []fullDiskProbe, probeFn func(fullDiskProbe) error) Status {
	for _, p := range probes {
		err := probeFn(p)
		if err == nil {
			return StatusGranted
		}
		if os.IsPermission(err) {
			return StatusDenied
		}
		if os.IsNotExist(err) {
			continue
		}
	}
	return StatusUnknown
}

func fullDiskAccessStatus() Status {
	home, _ := os.UserHomeDir()
	return probeFullDiskAccess(defaultFullDiskProbes(home), func(p fullDiskProbe) error {
		if p.isDir {
			_, err := os.ReadDir(p.path)
			return err
		}
		f, err := os.Open(p.path)
		if err != nil {
			return err
		}
		_ = f.Close()
		return nil
	})
}

func bundleIdentifier() string {
	identifier := C.deskpeer_bundle_identifier()
	if identifier == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(identifier))
	return C.GoString(identifier)
}

func screenRecordingStatus() Status {
	switch C.deskpeer_screen_recording_status() {
	case 1:
		return StatusGranted
	default:
		return StatusDenied
	}
}

func accessibilityStatus() Status {
	if C.deskpeer_accessibility_status() == 1 {
		return StatusGranted
	}
	return StatusDenied
}

func microphoneStatus() Status {
	switch C.deskpeer_microphone_status() {
	case 1:
		return StatusGranted
	case 2:
		return StatusDenied
	case 3:
		return StatusRestricted
	case 0:
		return StatusNotDetermined
	default:
		return StatusUnknown
	}
}

func RequestScreenRecording() Status {
	if screenRecordingStatus() == StatusGranted {
		return StatusGranted
	}
	C.deskpeer_request_screen_recording()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if screenRecordingStatus() == StatusGranted {
			return StatusGranted
		}
		time.Sleep(300 * time.Millisecond)
	}
	return screenRecordingStatus()
}

func RequestAccessibility() Status {
	if C.deskpeer_request_accessibility() == 1 {
		return StatusGranted
	}
	return StatusDenied
}

func RequestInputMonitoring() Status {
	if inputMonitoringStatus() == StatusGranted {
		return StatusGranted
	}
	C.deskpeer_request_input_monitoring()
	return inputMonitoringStatus()
}

func RequestMicrophone() Status {
	switch C.deskpeer_request_microphone() {
	case 1:
		return StatusGranted
	default:
		return microphoneStatus()
	}
}

func ResetAccess(kind Kind) error {
	service := ""
	switch kind {
	case KindScreenRecording:
		service = "ScreenCapture"
	case KindAccessibility:
		service = "Accessibility"
	case KindMicrophone:
		service = "Microphone"
	case KindInputMonitoring:
		service = "ListenEvent"
	case KindFullDiskAccess:
		service = "SystemPolicyAllFiles"
	default:
		return ErrSettingsUnavailable
	}
	ownIdentifier := bundleIdentifier()
	if ownIdentifier == "" {
		return ErrPermissionRepairUnavailable
	}
	identifiers := []string{ownIdentifier}
	if parent := strings.TrimSpace(os.Getenv("DESKPEER_PARENT_BUNDLE_ID")); parent != "" && parent != ownIdentifier {
		identifiers = append(identifiers, parent)
	}
	var failures []string
	var failure error
	for _, identifier := range identifiers {
		output, err := exec.Command("/usr/bin/tccutil", "reset", service, identifier).CombinedOutput()
		if err != nil {
			message := strings.TrimSpace(string(output))
			if message != "" && missingTCCEntry(message) {
				continue
			}
			if message == "" {
				message = err.Error()
			}
			failures = append(failures, identifier+": "+message)
			if failure == nil {
				failure = err
			}
		}
	}
	if len(failures) > 0 {
		return &RepairError{Kind: kind, Output: strings.Join(failures, "; "), Err: failure}
	}
	return nil
}

func missingTCCEntry(message string) bool {
	return strings.Contains(message, "No such bundle identifier") || strings.Contains(message, "-10814")
}

func openSettings(kind Kind) error {
	return openSystemSettings(kind)
}
