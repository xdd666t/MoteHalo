package instances

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"motehalo/backend/internal/ai/spi"
	"motehalo/backend/internal/core/i18n"
	"motehalo/backend/internal/core/process"
)

func terminalMarker(inst spi.ManagedInstance) string {
	return fmt.Sprintf("motehalo-cli-%x", sha256.Sum256([]byte(inst.ProfileDir)))
}
func terminalImages() []string {
	if runtime.GOOS == "windows" {
		return []string{"powershell.exe"}
	}
	return []string{"sh", "dash", "bash", "zsh"}
}
func matchesLaunchIdentity(inst spi.ManagedInstance) bool {
	return inst.LastPID != 0 && inst.LaunchIdentity != "" && process.LaunchIdentity(inst.LastPID) == inst.LaunchIdentity
}

// 需连续观测到同一实例，避免将瞬退的启动器当成常驻客户端。
func (s *Service) confirmLaunch(inst *spi.ManagedInstance, spec spi.InstanceLaunchSpec) error {
	inst.LaunchIdentity = ""
	if !spec.UseTerminal && inst.LastPID > 0 && len(spec.ImageNames) > 0 && !hasArgPrefix(spec.Args, "--user-data-dir=") && !hasArgPrefix(spec.Args, "--data-dir=") {
		inst.LaunchIdentity = process.LaunchIdentity(inst.LastPID)
	}
	deadline := time.Now().Add(5 * time.Second)
	var first time.Time
	for time.Now().Before(deadline) {
		if live := s.ResolveLivePID(*inst); live != 0 {
			if first.IsZero() {
				first = time.Now()
			}
			if time.Since(first) >= 500*time.Millisecond {
				if live != inst.LastPID {
					inst.LaunchIdentity = ""
				}
				inst.LastPID = live
				return nil
			}
		} else {
			first = time.Time{}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New(i18n.T("ai.instances.errLaunchUnconfirmed"))
}

func (s *Service) checkProfilePath(inst spi.ManagedInstance) error {
	root := s.ManagedRoot()
	target := filepath.Clean(inst.ProfileDir)
	if inst.ID == "" || inst.ID == "." || inst.Platform == "" || inst.Platform == "." || !IsPathInsideDir(target, root) || target != filepath.Join(root, inst.Platform, inst.ID) || filepath.Base(inst.ID) != inst.ID || filepath.Base(inst.Platform) != inst.Platform {
		return errors.New(i18n.T("ai.instances.errPathOutsideRoot"))
	}
	for _, dir := range []string{root, filepath.Dir(target), target} {
		st, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return errors.New(i18n.T("ai.instances.errPathSymlinkOrFile"))
		}
	}
	return nil
}

// 先准备完整替代目录，读取偏好或替换失败时保留原目录。
func resetDirectory(dir string, preserve bool) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return err
	}
	fresh, err := os.MkdirTemp(filepath.Dir(dir), ".reset-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(fresh)
	if preserve {
		for _, name := range []string{"settings.json", "keybindings.json"} {
			data, err := os.ReadFile(filepath.Join(dir, "User", name))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			user := filepath.Join(fresh, "User")
			if err = os.MkdirAll(user, 0700); err != nil {
				return err
			}
			if err = os.WriteFile(filepath.Join(user, name), data, 0600); err != nil {
				return err
			}
		}
	}
	backup := fresh + ".old"
	err = os.Rename(dir, backup)
	if errors.Is(err, os.ErrNotExist) {
		return os.Rename(fresh, dir)
	}
	if err != nil {
		return err
	}
	if err = os.Rename(fresh, dir); err != nil {
		return errors.Join(err, os.Rename(backup, dir))
	}
	return os.RemoveAll(backup)
}
