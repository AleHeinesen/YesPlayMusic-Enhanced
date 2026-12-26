//go:build !windows

package platform

import (
	"os/exec"
	"runtime"
	"strconv"
	"syscall"
)

func launchWindowsInstaller(setupPath string) error {
	return exec.Command(setupPath, "/SILENT", "/CLOSEAPPLICATIONS", "/RESTARTAPPLICATIONS").Start()
}

// relaunchAfterExit spawns a detached shell helper (new session via Setsid)
// that waits for pid to exit before launching the updated app with --relaunch.
func relaunchAfterExit(exe string, pid int) error {
	pidStr := strconv.Itoa(pid)
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		if bundleDir := macAppBundleDir(exe); bundleDir != "" {
			script := `pid="$1"; bundle="$2"; i=0; while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 150 ]; do sleep 0.1; i=$((i + 1)); done; sleep 0.2; open -n "$bundle" --args --relaunch`
			cmd = exec.Command("/bin/sh", "-c", script, "ypm-relaunch", pidStr, bundleDir)
		}
	}
	if cmd == nil {
		script := `pid="$1"; exe="$2"; i=0; while kill -0 "$pid" 2>/dev/null && [ "$i" -lt 150 ]; do sleep 0.1; i=$((i + 1)); done; sleep 0.2; exec "$exe" --relaunch`
		cmd = exec.Command("/bin/sh", "-c", script, "ypm-relaunch", pidStr, exe)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}
