package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log/slog"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"syngnat.top/deskpeer/internal/capture"
	"syngnat.top/deskpeer/internal/input"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/natmap"
	"syngnat.top/deskpeer/internal/natprobe"
	"syngnat.top/deskpeer/internal/permission"
)

type doctorOptions struct {
	asJSON     bool
	request    bool
	repair     bool
	capture    bool
	captureCLI bool
	input      bool
	nat        bool
	statusPath string
	framePath  string
}

func runDoctor(args []string) error {
	flags := flag.NewFlagSet("doctor", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	var options doctorOptions
	flags.BoolVar(&options.asJSON, "json", false, "print the report as JSON")
	flags.BoolVar(&options.request, "request", false, "ask macOS for missing privacy permissions")
	flags.BoolVar(&options.repair, "repair", false, "remove stale TCC entries before requesting macOS permissions")
	flags.BoolVar(&options.capture, "capture", true, "capture the primary display to verify screen access")
	flags.BoolVar(&options.captureCLI, "capture-cli", false, "capture with /usr/sbin/screencapture instead of ScreenCaptureKit")
	flags.BoolVar(&options.input, "input", false, "move and restore the pointer to verify Accessibility")
	flags.BoolVar(&options.nat, "nat", false, "probe STUN NAT type/port stride and router UPnP/NAT-PMP gateway")
	flags.StringVar(&options.statusPath, "write-status", permission.StatusPath(), "write the report to this file")
	flags.StringVar(&options.framePath, "capture-file", "", "optional PNG path for the captured frame")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected doctor arguments: %s", strings.Join(flags.Args(), " "))
	}
	if options.repair && !options.request {
		return fmt.Errorf("--repair requires --request")
	}
	repairError := ""
	if options.repair {
		snapshot := permission.Check()
		var failures []string
		if shouldResetScreenRecording(snapshot, options.capture) {
			if err := permission.ResetAccess(permission.KindScreenRecording); err != nil {
				failures = append(failures, err.Error())
			}
		}
		if snapshot.Accessibility != permission.StatusGranted {
			if err := permission.ResetAccess(permission.KindAccessibility); err != nil {
				failures = append(failures, err.Error())
			}
		}
		if snapshot.InputMonitoring != permission.StatusGranted {
			if err := permission.ResetAccess(permission.KindInputMonitoring); err != nil {
				failures = append(failures, err.Error())
			}
		}
		repairError = strings.Join(failures, "; ")
	}
	if options.request {
		permission.RequestScreenRecording()
		permission.RequestAccessibility()
		permission.RequestInputMonitoring()
	}
	report := collectPermissionReport(options.capture, options.captureCLI, options.input, options.framePath)
	report.ParentBundleID = strings.TrimSpace(os.Getenv("DESKPEER_PARENT_BUNDLE_ID"))
	report.RepairError = repairError
	if err := permission.WriteReport(options.statusPath, report); err != nil {
		return err
	}
	if options.asJSON {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	}
	printDoctorReport(report, options.statusPath)
	if options.nat {
		printDoctorNATReport()
	}
	return nil
}

func printDoctorNATReport() {
	stunURL := strings.TrimSpace(os.Getenv("DESKPEER_STUN_ADDR"))
	if stunURL == "" {
		stunURL = "stun:stun.syngnat.top:3478"
	} else if !strings.Contains(stunURL, ":") || (!strings.HasPrefix(strings.ToLower(stunURL), "stun:") && !strings.HasPrefix(strings.ToLower(stunURL), "stuns:")) {
		stunURL = "stun:" + stunURL
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	probe := natprobe.NewProber(nil).WarmUp(ctx, []string{stunURL})
	natmap.Default().WarmUp(ctx)
	gwMethod := natmap.Default().GatewayMethod()
	if gwMethod == "" {
		gwMethod = "none"
	}
	fmt.Printf("NAT type:        %s (step=%d, public=%s, p1=%d, p2=%d)\n",
		probe.Type, probe.PortStep, probe.PublicIP, probe.PrimaryPort, probe.SecondaryPort)
	fmt.Printf("Port map GW:     %s\n", gwMethod)
}

func shouldResetScreenRecording(snapshot permission.Snapshot, checkCapture bool) bool {
	if snapshot.ScreenRecording != permission.StatusGranted {
		return true
	}
	if !checkCapture {
		return false
	}
	backend := capture.New()
	monitors := backend.Monitors()
	if len(monitors) == 0 {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	frame, err := backend.Capture(ctx, monitors[0].ID)
	return err != nil || frame.Image == nil || !frameHasContent(frame.Image)
}

func writeStartupPermissionReport(logger *slog.Logger) {
	report := collectPermissionReport(false, false, false, "")
	if path := permission.StatusPath(); path != "" {
		if _, err := os.Stat(path); err == nil {
			logger.Info("preserving existing permission report", "path", path)
		} else if err := permission.WriteReport(path, report); err != nil {
			logger.Warn("write initial permission report", "err", err)
		}
	}
	logger.Info("platform permission preflight",
		"screen_recording", report.ScreenRecording,
		"accessibility", report.Accessibility,
		"microphone", report.Microphone,
		"monitors", report.MonitorCount,
	)
}

func collectPermissionReport(captureFrame, captureCLI, testInput bool, framePath string) permission.Report {
	report := permission.NewReport(permission.Check())
	ffmpeg, encoder, ffmpegErr := ffmpegReport()
	if ffmpegErr != nil {
		report.FFmpegError = ffmpegErr.Error()
	} else {
		report.FFmpeg = ffmpeg
		report.VideoEncoders = encoder
	}
	backend := capture.New()
	monitors := backend.Monitors()
	report.MonitorCount = len(monitors)
	if testInput {
		report.InputOK, report.InputError = testInputInjection(monitors)
	}
	if !captureFrame || len(monitors) == 0 {
		return report
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	frame, err := backend.Capture(ctx, monitors[0].ID)
	if err != nil {
		if captureCLI {
			if cliWidth, cliHeight, cliOK, cliErr := captureWithScreencapture(framePath); cliErr == nil {
				report.CaptureWidth = cliWidth
				report.CaptureHeight = cliHeight
				report.CaptureOK = cliOK
				return report
			} else {
				report.CaptureError = "screencapture: " + cliErr.Error()
				return report
			}
		}
		report.CaptureError = err.Error()
		if report.ScreenRecording == permission.StatusDenied {
			report.CaptureError = "screen capture failed; grant Screen Recording permission and restart DeskPeer: " + err.Error()
		}
		return report
	}
	if frame.Image == nil {
		report.CaptureError = "screen capture returned an empty frame"
		return report
	}
	bounds := frame.Image.Bounds()
	report.CaptureWidth = bounds.Dx()
	report.CaptureHeight = bounds.Dy()
	report.CaptureOK = frameHasContent(frame.Image)
	if !report.CaptureOK {
		report.CaptureError = "screen capture returned an all-black frame"
	}
	if framePath != "" && report.CaptureOK {
		if err := writeCapturePNG(framePath, frame.Image); err != nil {
			report.CaptureError = "write capture: " + err.Error()
		}
	}
	return report
}

func captureWithScreencapture(framePath string) (int, int, bool, error) {
	path := framePath
	cleanup := func() {}
	if path == "" {
		file, err := os.CreateTemp("", "deskpeer-screencapture-*.png")
		if err != nil {
			return 0, 0, false, err
		}
		path = file.Name()
		_ = file.Close()
		cleanup = func() { _ = os.Remove(path) }
	}
	defer cleanup()
	if err := exec.Command("/usr/sbin/screencapture", "-x", path).Run(); err != nil {
		return 0, 0, false, err
	}
	file, err := os.Open(path)
	if err != nil {
		return 0, 0, false, err
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		return 0, 0, false, err
	}
	bounds := img.Bounds()
	return bounds.Dx(), bounds.Dy(), frameHasContent(img), nil
}

func testInputInjection(monitors []capture.Monitor) (bool, string) {
	virtual := capture.VirtualBounds(monitors)
	if virtual.Dx() <= 0 || virtual.Dy() <= 0 {
		return false, "virtual desktop bounds are unavailable"
	}
	originalX, originalY, ok := input.CurrentCursorPosition()
	if !ok {
		return false, "cursor position is unavailable"
	}
	defer func() {
		_ = input.New().Inject(input.Event{
			Type: "mouse", Action: "move",
			X: (originalX - float64(virtual.Min.X)) / float64(virtual.Dx()),
			Y: (originalY - float64(virtual.Min.Y)) / float64(virtual.Dy()),
		})
	}()
	const x, y = 0.25, 0.25
	if err := input.New().Inject(input.Event{Type: "mouse", Action: "move", X: x, Y: y}); err != nil {
		return false, err.Error()
	}
	time.Sleep(150 * time.Millisecond)
	gotX, gotY, ok := input.CurrentCursorPosition()
	if !ok {
		return false, "cursor position is unavailable after injection"
	}
	wantX := float64(virtual.Min.X) + x*float64(virtual.Dx())
	wantY := float64(virtual.Min.Y) + y*float64(virtual.Dy())
	if math.Abs(gotX-wantX) > 3 || math.Abs(gotY-wantY) > 3 {
		return false, fmt.Sprintf("cursor at (%.1f, %.1f), want (%.1f, %.1f)", gotX, gotY, wantX, wantY)
	}
	return true, ""
}

func ffmpegReport() (string, string, error) {
	path, err := mediaexec.FindFFmpeg()
	if err != nil {
		return "", "", err
	}
	out, _ := exec.Command(path, "-hide_banner", "-encoders").Output()
	text := string(out)
	var encoders []string
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" || runtime.GOOS == "linux" {
		for _, name := range []string{"libsvtav1", "libaom-av1", "av1_mf", "av1_nvenc", "av1_qsv", "libvpx-vp9", "libvpx"} {
			if strings.Contains(text, name) {
				encoders = append(encoders, name)
			}
		}
	}
	return path, strings.Join(encoders, ","), nil
}

func frameHasContent(img image.Image) bool {
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return false
	}
	stepX := max(1, bounds.Dx()/64)
	stepY := max(1, bounds.Dy()/64)
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r, g, b, a := img.At(x, y).RGBA()
			if r|g|b != 0 && a != 0 {
				return true
			}
		}
	}
	return false
}

func writeCapturePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := png.Encode(file, img); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func printDoctorReport(report permission.Report, statusPath string) {
	fmt.Println("DeskPeer Agent doctor")
	fmt.Printf("Platform:        %s/%s\n", report.Platform, report.Arch)
	if report.BundleID != "" {
		fmt.Printf("Bundle ID:       %s\n", report.BundleID)
	}
	fmt.Printf("Screen Recording:%s\n", doctorStatusSuffix(report.ScreenRecording))
	fmt.Printf("Accessibility:   %s\n", doctorStatusSuffix(report.Accessibility))
	fmt.Printf("Microphone:      %s\n", doctorStatusSuffix(report.Microphone))
	fmt.Printf("Displays:        %d\n", report.MonitorCount)
	if report.CaptureOK {
		fmt.Printf("Capture:         ok %dx%d\n", report.CaptureWidth, report.CaptureHeight)
	} else if report.CaptureError != "" {
		fmt.Printf("Capture:         failed: %s\n", report.CaptureError)
	} else {
		fmt.Println("Capture:         not checked")
	}
	if report.InputOK {
		fmt.Println("Input injection: ok")
	} else if report.InputError != "" {
		fmt.Printf("Input injection: failed: %s\n", report.InputError)
	}
	if report.FFmpeg != "" {
		fmt.Printf("FFmpeg:          %s\n", report.FFmpeg)
		if report.VideoEncoders != "" {
			fmt.Printf("Video encoders: %s\n", report.VideoEncoders)
		} else {
			fmt.Println("Video encoder:   not detected")
		}
	} else {
		fmt.Printf("FFmpeg:          unavailable: %s\n", report.FFmpegError)
	}
	if report.RepairError != "" {
		fmt.Printf("Permission fix:  failed: %s\n", report.RepairError)
	}
	if statusPath != "" {
		fmt.Printf("Report:          %s\n", statusPath)
	}
}

func doctorStatusSuffix(status permission.Status) string {
	switch status {
	case permission.StatusGranted:
		return " granted"
	case permission.StatusDenied:
		return " not granted"
	case permission.StatusNotDetermined:
		return " not requested"
	case permission.StatusRestricted:
		return " restricted"
	case permission.StatusUnsupported:
		return " unsupported"
	default:
		return " unknown"
	}
}
