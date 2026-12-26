//go:build windows

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// launchWindowsInstaller starts an Inno Setup installer with native UAC
// elevation via ShellExecuteW so Program Files installs update cleanly without
// hitting CreateProcessW ERROR_ELEVATION_REQUIRED (740) or flashing a console.
func launchWindowsInstaller(setupPath string) error {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(setupPath)
	if err != nil {
		return err
	}
	args, err := windows.UTF16PtrFromString("/SILENT /CLOSEAPPLICATIONS /RESTARTAPPLICATIONS")
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, args, nil, windows.SW_SHOWNORMAL)
}

// relaunchAfterExit spawns a hidden, detached helper that waits for pid to
// exit and release the single-instance lock before starting exe with
// --relaunch. The target path is passed via YPM_RELAUNCH_EXE to avoid shell
// quoting and Unicode path issues.
func relaunchAfterExit(exe string, pid int) error {
	env := append(os.Environ(), "YPM_RELAUNCH_EXE="+exe)
	flags := uint32(windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS)

	if ps, err := exec.LookPath("powershell.exe"); err == nil {
		script := fmt.Sprintf(
			`$p = Get-Process -Id %d -ErrorAction SilentlyContinue; if ($p) { $p.WaitForExit(15000) | Out-Null }; Start-Sleep -Milliseconds 250; Start-Process -FilePath $env:YPM_RELAUNCH_EXE -ArgumentList '--relaunch'`,
			pid,
		)
		cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", script)
		cmd.Env = env
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
		return cmd.Start()
	}

	cmd := exec.Command("cmd.exe", "/C", `ping -n 3 127.0.0.1 >nul & start "" "%YPM_RELAUNCH_EXE%" --relaunch`)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: flags}
	return cmd.Start()
}
