//go:build !windows

package agcli

import "os"

func prepareExecutableBinaryFile(path string) error { return os.Chmod(path, 0o755) }

func ensureUserPathContains(_ string) error { return nil }
