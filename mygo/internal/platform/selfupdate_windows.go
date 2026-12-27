//go:build windows

package platform

import "golang.org/x/sys/windows"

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
	args, err := windows.UTF16PtrFromString("/SILENT /CLOSEAPPLICATIONS /RESTARTAPPLICATIONS /RELAUNCH=1")
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, args, nil, windows.SW_SHOWNORMAL)
}
