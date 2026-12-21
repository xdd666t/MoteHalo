package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	fromLegacyEnvKey = "MOTEHALO_FROM_LEGACY_MOTE"
	// forwarderMarker identifies this tiny compatibility forwarder in release update bundles.
	forwarderMarker = "MOTEHALO_LEGACY_FORWARDER_V1"
)

func main() {
	_ = forwarderMarker
	selfExe, err := os.Executable()
	if err != nil || strings.TrimSpace(selfExe) == "" {
		return
	}
	if realSelf, evalErr := filepath.EvalSymlinks(selfExe); evalErr == nil && strings.TrimSpace(realSelf) != "" {
		selfExe = realSelf
	}
	exeDir := filepath.Dir(selfExe)
	targetName := "motehalo"
	if runtime.GOOS == "windows" {
		targetName = "MoteHalo.exe"
	}
	targetExe := filepath.Join(exeDir, targetName)
	if strings.EqualFold(filepath.Clean(targetExe), filepath.Clean(selfExe)) {
		return
	}
	info, statErr := os.Stat(targetExe)
	if statErr != nil || info.IsDir() {
		return
	}

	workDir, wdErr := os.Getwd()
	if wdErr != nil || strings.TrimSpace(workDir) == "" {
		workDir = exeDir
	}
	env := withEnv(os.Environ(), fromLegacyEnvKey, "1")
	_ = launchTarget(targetExe, os.Args[1:], workDir, env)
}

func withEnv(base []string, key, val string) []string {
	prefix := key + "="
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if len(entry) >= len(prefix) && strings.EqualFold(entry[:len(prefix)], prefix) {
			continue
		}
		out = append(out, entry)
	}
	return append(out, prefix+val)
}
