package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"syngnat.top/deskpeer/internal/hostsession"
	"syngnat.top/deskpeer/internal/mediaexec"
	"syngnat.top/deskpeer/internal/permission"
	"syngnat.top/deskpeer/internal/sessionstore"
)

type managedAgentState struct {
	mu        sync.Mutex
	opMu      sync.Mutex
	cmd       *exec.Cmd
	guard     *managedProcessGuard
	done      chan struct{}
	prevDone  chan struct{}
	wanted                  bool
	shareOnly               bool
	reconcileRetryScheduled bool
	gen                     uint64
	err                     string
}

func managedAgentIdentityPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_MANAGED_AGENT_IDENTITY_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "managed-agent-identity.json")
}

func managedAgentGuestCodePath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_MANAGED_AGENT_GUEST_CODE_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "managed-guest-code.json")
}

func managedAgentLogPath() string {
	if path := strings.TrimSpace(os.Getenv("DESKPEER_MANAGED_AGENT_LOG_PATH")); path != "" {
		if absolute, err := filepath.Abs(path); err == nil {
			return absolute
		}
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = "."
	}
	return filepath.Join(dir, "DeskPeer", "managed-agent.log")
}

func managedAgentStderrLogPath() string {
	return strings.TrimSuffix(managedAgentLogPath(), ".log") + "-stderr.log"
}

func openManagedAgentStderrFile() *os.File {
	path := managedAgentStderrLogPath()
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil
	}
	return f
}

func managedTargetDeviceName() string {
	if name := strings.TrimSpace(os.Getenv("DESKPEER_DEVICE_NAME")); name != "" {
		return name
	}
	if name, err := os.Hostname(); err == nil && strings.TrimSpace(name) != "" {
		return name
	}
	return "DeskPeer PC"
}

func managedAgentExecutable() (string, error) {
	var candidates []string
	platformDir := runtime.GOOS + "-" + runtime.GOARCH
	if path := strings.TrimSpace(os.Getenv("DESKPEER_AGENT_EXE")); path != "" {
		candidates = append(candidates, path)
	}
	if dir, err := mygo.App.Path(mygo.PathResources); err == nil && strings.TrimSpace(dir) != "" {
		candidates = append(candidates,
			filepath.Join(dir, "DeskPeerAgent.app", "Contents", "MacOS", "deskpeer-agent"),
			filepath.Join(dir, "deskpeer-agent.exe"),
			filepath.Join(dir, "deskpeer-agent"),
			filepath.Join(dir, "windows-amd64", "deskpeer-agent.exe"),
			filepath.Join(dir, "windows-amd64", "deskpeer-agent"),
		)
	}
	if executable, err := os.Executable(); err == nil {
		dir := filepath.Dir(executable)
		candidates = append(candidates,
			filepath.Join(dir, "deskpeer-agent.exe"),
			filepath.Join(dir, "deskpeer-agent"),
			filepath.Join(dir, "..", "Resources", "deskpeer-agent.exe"),
			filepath.Join(dir, "..", "Resources", "deskpeer-agent"),
		)
	}
	if appIsDev() {
		if cwd, err := os.Getwd(); err == nil {
			candidates = append(candidates,
				filepath.Join(cwd, "resources", platformDir, "DeskPeerAgent.app", "Contents", "MacOS", "deskpeer-agent"),
				filepath.Join(cwd, "resources", platformDir, "deskpeer-agent.exe"),
				filepath.Join(cwd, "resources", platformDir, "deskpeer-agent"),
				filepath.Join(cwd, "resources", "windows-amd64", "deskpeer-agent.exe"),
				filepath.Join(cwd, "resources", "windows-amd64", "deskpeer-agent"),
				filepath.Join(cwd, "build", platformDir, "deskpeer-agent.exe"),
				filepath.Join(cwd, "build", platformDir, "deskpeer-agent"),
				filepath.Join(cwd, "build", "windows-amd64", "deskpeer-agent.exe"),
				filepath.Join(cwd, "build", "windows-amd64", "deskpeer-agent"),
			)
		}
	}
	seen := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		candidate = filepath.Clean(candidate)
		if seen[candidate] {
			continue
		}
		seen[candidate] = true
		info, err := os.Stat(candidate)
		if err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return "", errors.New("deskpeer-agent is missing from the DeskPeer client package")
}

func (a *app) newManagedAgentCommand(executable, baseURL string, shareOnly bool) (*exec.Cmd, error) {
	return a.newManagedAgentCommandWithReplaceMode(executable, baseURL, shareOnly, "stale")
}

func (a *app) newManagedAgentCommandWithReplaceMode(executable, baseURL string, shareOnly bool, replaceLockMode string) (*exec.Cmd, error) {
	launchExecutable := executable
	if appIsDev() {
		if runtime.GOOS != "darwin" {
			if repoRoot, ok := devAgentRepoRoot(); ok {
				stale := executable == ""
				if !stale {
					stale, _ = devAgentStale(repoRoot, executable)
				}
				if stale {
					staged, buildErr := stageBuiltManagedAgent(repoRoot)
					if buildErr == nil {
						launchExecutable = staged
					} else {
						if executable == "" {
							return nil, fmt.Errorf("build development agent: %w", buildErr)
						}
						log.Printf("build development agent failed (%v); falling back to %s", buildErr, executable)
					}
				}
			}
		}
		if launchExecutable == executable && shouldStageManagedAgent() {
			staged, err := stageManagedAgentExecutable(executable)
			if err != nil {
				return nil, fmt.Errorf("stage development agent: %w", err)
			}
			launchExecutable = staged
		}
	}
	cmd := exec.Command(launchExecutable)
	env := []string{
		"DESKPEER_URL=" + baseURL,
		"DESKPEER_PARENT_BUNDLE_ID=" + macBundleIdentifier(),
		"DESKPEER_SESSION_PATH=" + sessionstore.DefaultPath(),
		"DESKPEER_IDENTITY_PATH=" + managedAgentIdentityPath(),
		"DESKPEER_GUEST_CODE_PATH=" + managedAgentGuestCodePath(),
		"DESKPEER_UNATTENDED_PATH=" + unattendedStatePath(),
		"DESKPEER_LOG_FILE=" + managedAgentLogPath(),
		"DESKPEER_HOST_SESSION_PATH=" + hostsession.StatePath(),
		"DESKPEER_HOST_SESSION_COMMAND_PATH=" + hostsession.CommandPath(),
		"DESKPEER_HOST_POLICY_PATH=" + hostsession.PolicyPath(),
		"DESKPEER_HOST_APPROVAL_PATH=" + hostsession.ApprovalStatePath(),
		"DESKPEER_HOST_APPROVAL_COMMAND_PATH=" + hostsession.ApprovalCommandPath(),
		"DESKPEER_PERMISSION_STATUS_PATH=" + permission.StatusPath(),
		"DESKPEER_DEVICE_NAME=" + managedTargetDeviceName(),
		"DESKPEER_PARENT_PID=" + strconv.Itoa(os.Getpid()),
	}
	if appIsDev() {
		env = append(env, "DESKPEER_DEV_CWD=1")
	}
	if ffmpeg, ffmpegErr := mediaexec.FindFFmpeg(); ffmpegErr == nil {
		env = append(env, "DESKPEER_FFMPEG_PATH="+ffmpeg)
	}
	if strings.TrimSpace(replaceLockMode) != "" {
		env = append(env, "DESKPEER_REPLACE_LOCK_MODE="+strings.TrimSpace(replaceLockMode))
	}
	if shareOnly {
		env = append(env, "DESKPEER_SHARE_ONLY=1")
	}
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	configureManagedAgentProcess(cmd)
	return cmd, nil
}

var (
	isWindowsServiceRunningFn  = func(a *app) bool { return a.isWindowsServiceRunning() }
	syncWindowsServiceConfigFn func(a *app, baseURL string, shareOnly bool) error
	windowsServiceConfigNeedsAccountSyncFn = windowsServiceConfigNeedsAccountSync
	windowsServiceReconcileRetryDelay      = 4 * time.Second
	managedAgentRespawnDelay               = 2 * time.Second
	managedAgentRespawnFn                  func(a *app, mode string)
)

func callSyncWindowsServiceConfig(a *app, baseURL string, shareOnly bool) error {
	if syncWindowsServiceConfigFn != nil {
		return syncWindowsServiceConfigFn(a, baseURL, shareOnly)
	}
	return a.syncWindowsServiceConfig(baseURL, shareOnly)
}

func (a *app) hasRunningUserManagedAgent() bool {
	a.managed.mu.Lock()
	running := a.managed.cmd != nil
	a.managed.mu.Unlock()
	return running
}

// reconcileWindowsServiceAgentAsync heals the Windows service handoff whenever
// DeskPeerService comes up (or recovers from a transient config sync error)
// while a signed-in user-mode fallback managed-agent is running or
// service-agent.json is still stuck in DESKPEER_SHARE_ONLY=1. It never kicks
// an active incoming remote session; once idle it rewrites service-agent.json
// to account mode (DESKPEER_REPLACE_LOCK_MODE=force) and stops the fallback
// user-mode process so DeskPeerService takes over for lock screen/UAC/auto-unlock.
func (a *app) reconcileWindowsServiceAgentAsync() {
	if a == nil || a.quitting.Load() {
		return
	}
	a.update(func() {
		if a.guestMode || a.quitting.Load() || a.user.ID == "" || a.hostSessionActive {
			return
		}
		baseURL := ""
		if c := a.apiClient(); c != nil {
			baseURL = c.BaseURL()
		}
		hasUserAgent := a.hasRunningUserManagedAgent()
		needCfgSync := windowsServiceConfigNeedsAccountSyncFn(baseURL)
		needMemSync := a.getWinServiceSyncErr() != "" || a.getWinServiceAuthExpired()
		if !a.winServiceReconciling.CompareAndSwap(false, true) {
			return
		}
		initialLocalID := a.localDeviceID()
		initialLocalInList := initialLocalID != "" && deviceIDIn(a.devices, initialLocalID)
		go func() {
			defer a.winServiceReconciling.Store(false)
			runningProcess := isWindowsServiceProcessRunningFn(a)
			matchedInstall := isWindowsServiceRunningFn(a)
			if !runningProcess && !matchedInstall {
				return
			}
			a.refreshWinServiceAuthStatusFromDisk()
			needSessSync := needMemSync || windowsServiceSessionNeedsSyncFn(a)
			if !hasUserAgent && !needCfgSync && !needSessSync {
				return
			}
			if err := callSyncWindowsServiceConfig(a, baseURL, false); err != nil {
				log.Printf("reconcile windows service config: %v", err)
				a.refreshLocalHostHealthAsync()
				return
			}
			a.update(func() {
				if a.guestMode || a.quitting.Load() || a.user.ID == "" || a.hostSessionActive {
					return
				}
				if a.hasRunningUserManagedAgent() {
					if matchedInstall {
						log.Printf("DeskPeerService is ready; handing off from user-mode managed agent")
						a.stopUserManagedAgentForServiceDefer()
						go a.watchManagedAgentIdentity(initialLocalID, initialLocalInList)
					}
				} else {
					a.managed.mu.Lock()
					a.managed.gen++
					a.managed.mu.Unlock()
				}
			})
			a.refreshLocalHostHealthAsync()
		}()
	})
}

func (a *app) scheduleFastWindowsServiceReconcile() {
	if a == nil || a.quitting.Load() {
		return
	}
	a.managed.mu.Lock()
	if a.managed.reconcileRetryScheduled {
		a.managed.mu.Unlock()
		return
	}
	a.managed.reconcileRetryScheduled = true
	a.managed.mu.Unlock()

	delay := windowsServiceReconcileRetryDelay
	if delay <= 0 {
		delay = 4 * time.Second
	}
	time.AfterFunc(delay, func() {
		a.managed.mu.Lock()
		a.managed.reconcileRetryScheduled = false
		a.managed.mu.Unlock()
		a.reconcileWindowsServiceAgentAsync()
	})
}

func (a *app) startManagedAgent() {
	a.startManagedAgentWithReplaceMode("stale")
}

func (a *app) stopUserManagedAgentForServiceDefer() {
	a.managed.mu.Lock()
	a.managed.gen++
	cmd := a.managed.cmd
	guard := a.managed.guard
	done := a.managed.done
	a.managed.cmd = nil
	a.managed.guard = nil
	a.managed.done = nil
	a.managed.shareOnly = false
	if done != nil {
		a.managed.prevDone = done
	}
	a.managed.wanted = true
	a.managed.err = ""
	a.managed.mu.Unlock()

	if guard != nil {
		guard.Terminate(cmd, done)
		return
	}
	if cmd != nil && cmd.Process != nil {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			log.Printf("stop managed agent for windows service: %v", err)
		}
	}
}

func (a *app) startManagedAgentWithReplaceMode(replaceLockMode string) {
	if a.guestMode || a.quitting.Load() {
		return
	}
	shareOnly := a.user.ID == ""
	baseURL := a.client.BaseURL()
	initialLocalID := a.localDeviceID()
	initialLocalInList := initialLocalID != "" && deviceIDIn(a.devices, initialLocalID)
	if isWindowsServiceRunningFn(a) {
		syncErr := callSyncWindowsServiceConfig(a, baseURL, shareOnly)
		if shouldDeferToWindowsService(true, true, syncErr) {
			a.stopUserManagedAgentForServiceDefer()
			if !shareOnly {
				go a.watchManagedAgentIdentity(initialLocalID, initialLocalInList)
			}
			return
		}
		log.Printf("sync windows service config failed (%v); falling back to user-mode managed agent", syncErr)
		if !shareOnly {
			a.scheduleFastWindowsServiceReconcile()
		}
	} else if !shareOnly && isWindowsServiceProcessRunningFn(a) {
		go func() {
			_ = callSyncWindowsServiceConfig(a, baseURL, false)
			a.refreshLocalHostHealthAsync()
		}()
	}
	a.managed.mu.Lock()
	if a.managed.cmd != nil {
		sameMode := a.managed.shareOnly == shareOnly
		a.managed.mu.Unlock()
		if sameMode {
			return
		}
		a.stopManagedAgent()
		if replaceLockMode == "" {
			replaceLockMode = "force"
		}
		a.managed.mu.Lock()
		if a.managed.cmd != nil {
			a.managed.mu.Unlock()
			return
		}
	}
	a.managed.wanted = true
	a.managed.shareOnly = shareOnly
	a.managed.err = ""
	a.managed.gen++
	gen := a.managed.gen
	a.managed.mu.Unlock()

	go a.runManagedAgentStart(gen, baseURL, shareOnly, replaceLockMode, initialLocalID, initialLocalInList)
}

func (a *app) runManagedAgentStart(gen uint64, baseURL string, shareOnly bool, replaceLockMode, initialLocalID string, initialLocalInList bool) {
	a.managed.opMu.Lock()
	defer a.managed.opMu.Unlock()

	a.managed.mu.Lock()
	prevDone := a.managed.prevDone
	a.managed.prevDone = nil
	if !a.managed.wanted || a.managed.gen != gen || a.managed.cmd != nil || a.quitting.Load() {
		a.managed.mu.Unlock()
		return
	}
	a.managed.mu.Unlock()

	if prevDone != nil {
		select {
		case <-prevDone:
		case <-time.After(2 * time.Second):
		}
		_ = hostsession.ClearState(hostsession.StatePath())
		_ = hostsession.ClearApproval(hostsession.ApprovalStatePath())
		_ = hostsession.ClearApprovalCommand(hostsession.ApprovalCommandPath())
	}

	fail := func(err error) {
		a.managed.mu.Lock()
		if a.managed.gen == gen {
			a.managed.wanted = false
			a.managed.err = err.Error()
		}
		a.managed.mu.Unlock()
		log.Printf("start managed agent: %v", err)
	}

	if warning := staleDevMacAgentWarning(); warning != "" {
		log.Printf("WARNING: %s", warning)
	}
	executable, err := managedAgentExecutable()
	if err != nil {
		if appIsDev() && runtime.GOOS != "darwin" {
			if _, ok := devAgentRepoRoot(); ok {
				executable = ""
				err = nil
			}
		}
		if err != nil {
			fail(err)
			return
		}
	}
	cmd, err := a.newManagedAgentCommandWithReplaceMode(executable, baseURL, shareOnly, replaceLockMode)
	if err != nil {
		fail(err)
		return
	}
	stderrFile := openManagedAgentStderrFile()
	if stderrFile != nil {
		cmd.Stderr = stderrFile
	}

	a.managed.mu.Lock()
	if !a.managed.wanted || a.managed.gen != gen || a.managed.cmd != nil || a.quitting.Load() {
		a.managed.mu.Unlock()
		if stderrFile != nil {
			_ = stderrFile.Close()
		}
		cleanupStagedAgentCommand(cmd)
		return
	}
	if err := cmd.Start(); err != nil {
		if a.managed.gen == gen {
			a.managed.wanted = false
			a.managed.err = err.Error()
		}
		a.managed.mu.Unlock()
		if stderrFile != nil {
			_ = stderrFile.Close()
		}
		cleanupStagedAgentCommand(cmd)
		log.Printf("start managed agent process: %v", err)
		return
	}
	if stderrFile != nil {
		_ = stderrFile.Close()
	}
	guard := attachManagedAgentProcess(cmd)
	done := make(chan struct{})
	a.managed.cmd = cmd
	a.managed.guard = guard
	a.managed.done = done
	a.managed.shareOnly = shareOnly
	a.managed.mu.Unlock()

	log.Printf("managed agent started: %s", cmd.Path)
	go a.waitManagedAgent(cmd, guard, done)
	if !shareOnly {
		go a.watchManagedAgentIdentity(initialLocalID, initialLocalInList)
	}
}

const (
	managedAgentExitAlreadyRunning = 3
	managedAgentExitAuthExpired    = 4
)

func managedAgentExitCode(err error) (int, bool) {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode(), true
	}
	return 0, false
}

func shouldRespawnManagedAgent(err error) bool {
	code, ok := managedAgentExitCode(err)
	if ok && (code == managedAgentExitAlreadyRunning || code == managedAgentExitAuthExpired) {
		return false
	}
	return true
}

func (a *app) waitManagedAgent(cmd *exec.Cmd, guard *managedProcessGuard, done chan struct{}) {
	err := cmd.Wait()
	guard.Close()
	close(done)
	cleanupStagedAgentCommand(cmd)
	code, hasExitCode := managedAgentExitCode(err)
	respawn := shouldRespawnManagedAgent(err)
	a.managed.mu.Lock()
	current := a.managed.cmd == cmd
	if current {
		a.managed.cmd = nil
		a.managed.guard = nil
		a.managed.done = nil
		a.managed.shareOnly = false
	}
	if a.managed.prevDone == done {
		a.managed.prevDone = nil
	}
	if current && !respawn {
		a.managed.wanted = false
	}
	wanted := a.managed.wanted
	a.managed.mu.Unlock()
	if !respawn {
		if hasExitCode && code == managedAgentExitAuthExpired {
			log.Printf("managed agent exited due to expired auth (exit code %d); stopping blind respawn", code)
			if current && !a.quitting.Load() {
				go a.recoverManagedAgentAuthExpired()
			}
			return
		}
		log.Printf("managed agent already running in another DeskPeer instance; skipping respawn")
		return
	}
	if err != nil {
		log.Printf("managed agent exited: %v", err)
	}
	if current && !a.quitting.Load() {
		_ = hostsession.ClearState(hostsession.StatePath())
		_ = hostsession.ClearApproval(hostsession.ApprovalStatePath())
		_ = hostsession.ClearApprovalCommand(hostsession.ApprovalCommandPath())
		a.update(func() {
			a.clearHostSessionUI()
		})
	}
	if !current || !wanted || a.quitting.Load() {
		return
	}
	time.Sleep(managedAgentRespawnDelay)
	a.update(func() {
		if managedAgentRespawnFn != nil {
			managedAgentRespawnFn(a, "stale")
			return
		}
		a.startManagedAgentWithReplaceMode("stale")
	})
}

func (a *app) recoverManagedAgentAuthExpired() {
	if a == nil || a.quitting.Load() {
		return
	}
	signedIn := false
	a.update(func() {
		signedIn = a.user.ID != "" && !a.guestMode
	})
	if !signedIn {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	c := a.apiClient()
	var err error
	if c != nil && c.AccessValid(time.Now(), sessionAccessMargin) {
		if _, meErr := c.Me(ctx); meErr == nil {
			a.persistLocalSessionOnly()
		} else if sessionInvalid(meErr) {
			err = a.forceRefreshAccessToken(ctx)
		} else {
			err = meErr
		}
	} else {
		err = a.forceRefreshAccessToken(ctx)
	}
	if err == nil {
		a.update(func() {
			if a.user.ID != "" && !a.guestMode && !a.quitting.Load() {
				a.startManagedAgentWithReplaceMode("force")
			}
		})
		return
	}
	a.managed.mu.Lock()
	a.managed.err = readableError(err)
	a.managed.mu.Unlock()
	a.refreshLocalHostHealthAsync()
}

func (a *app) stopManagedAgent() {
	a.managed.mu.Lock()
	a.managed.wanted = false
	a.managed.gen++
	cmd := a.managed.cmd
	guard := a.managed.guard
	done := a.managed.done
	a.managed.cmd = nil
	a.managed.guard = nil
	a.managed.done = nil
	a.managed.shareOnly = false
	if done != nil {
		a.managed.prevDone = done
	}
	a.managed.mu.Unlock()
	if cmd == nil && isWindowsServiceRunningFn(a) {
		return
	}
	_ = hostsession.ClearState(hostsession.StatePath())
	_ = hostsession.ClearApproval(hostsession.ApprovalStatePath())
	_ = hostsession.ClearApprovalCommand(hostsession.ApprovalCommandPath())
	_ = os.Remove(managedAgentGuestCodePath())
	if guard != nil {
		guard.Terminate(cmd, done)
		return
	}
	if cmd != nil && cmd.Process != nil {
		if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			log.Printf("stop managed agent: %v", err)
		}
	}
}

func (a *app) stopManagedAgentAndWait() {
	a.stopManagedAgent()
	a.managed.opMu.Lock()
	defer a.managed.opMu.Unlock()
	a.managed.mu.Lock()
	done := a.managed.prevDone
	a.managed.prevDone = nil
	a.managed.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	if !isWindowsServiceRunningFn(a) {
		_ = hostsession.ClearState(hostsession.StatePath())
		_ = hostsession.ClearApproval(hostsession.ApprovalStatePath())
		_ = hostsession.ClearApprovalCommand(hostsession.ApprovalCommandPath())
		_ = os.Remove(managedAgentGuestCodePath())
	}
}

func (a *app) restartManagedAgent() {
	if a.guestMode || a.quitting.Load() {
		return
	}
	a.managed.mu.Lock()
	wanted := a.managed.wanted
	a.managed.mu.Unlock()
	if !wanted && a.user.ID == "" {
		return
	}
	a.stopManagedAgent()
	a.startManagedAgentWithReplaceMode("force")
}

func (a *app) watchManagedAgentIdentity(initialID string, initialKnownInList bool) {
	initialID = strings.TrimSpace(initialID)
	for attempt := 0; attempt < 90; attempt++ {
		a.managed.mu.Lock()
		wanted := a.managed.wanted
		a.managed.mu.Unlock()
		if !wanted {
			return
		}
		loaded := loadLocalAgentState("")
		devID := strings.TrimSpace(loaded.DeviceID)
		if devID != "" && (devID != initialID || initialKnownInList) {
			a.update(func() {
				a.refreshLocalAgentState()
				a.ensureNonLocalSelection()
				a.requestDeviceRefresh()
			})
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}
