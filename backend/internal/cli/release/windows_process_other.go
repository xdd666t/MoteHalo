//go:build !windows

package release

func stopMoteProcessesNative(_ string) int {
	return -1
}
