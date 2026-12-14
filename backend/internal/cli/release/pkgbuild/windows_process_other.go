//go:build !windows

package pkgbuild

func stopMoteProcessesNative(_ string) int {
	return -1
}
