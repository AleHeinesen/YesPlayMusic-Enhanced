//go:build darwin

package platform

import "os/exec"

func readOSSystemProxy() (proxy, direct string) {
	out, _ := exec.Command("/usr/sbin/scutil", "--proxy").Output()
	return parseScutil(string(out))
}
