//go:build !windows

package pkgbuild

func stopMoteHaloProcessesNative(_ string) int {
	return -1
}
