//go:build !windows

package platform

import "os/exec"

func launchWindowsInstaller(setupPath string) error {
	return exec.Command(setupPath, "/SILENT", "/CLOSEAPPLICATIONS", "/RESTARTAPPLICATIONS", "/RELAUNCH=1").Start()
}
