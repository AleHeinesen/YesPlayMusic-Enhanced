//go:build !darwin && !windows

package platform

func readOSSystemProxy() (proxy, direct string) {
	return "", ""
}
