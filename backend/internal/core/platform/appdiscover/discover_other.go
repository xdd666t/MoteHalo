//go:build !windows && !darwin && !linux

package appdiscover

func invalidateCachePlatform() {}

func findInstalledPlatform(_ string, _ bool, _ Query) string {
	return ""
}
