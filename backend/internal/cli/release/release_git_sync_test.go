package release

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildCreateReleasePayloadTargetCommitish(t *testing.T) {
	with := buildCreateReleasePayload("v1.2.3", "MoteHalo v1.2.3", "body", "  abc123 ", false, false)
	if with["target_commitish"] != "abc123" {
		t.Fatalf("target_commitish = %v, want abc123", with["target_commitish"])
	}
	without := buildCreateReleasePayload("v1.2.3", "MoteHalo v1.2.3", "body", "", true, true)
	if _, ok := without["target_commitish"]; ok {
		t.Fatalf("空 targetCommitish 不应写入请求体")
	}
	if without["draft"] != true || without["prerelease"] != true {
		t.Fatalf("draft/prerelease 未透传: %v", without)
	}
}

func runGitForTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func initTestGitRepoPair(t *testing.T, withIdentity bool) (work string, remote string) {
	t.Helper()
	root := t.TempDir()
	remote = filepath.Join(root, "remote.git")
	work = filepath.Join(root, "work")
	runGitForTest(t, root, "init", "-q", "--bare", remote)
	runGitForTest(t, root, "init", "-q", work)
	runGitForTest(t, work, "remote", "add", "origin", remote)
	if withIdentity {
		runGitForTest(t, work, "config", "user.name", "motehalo-test")
		runGitForTest(t, work, "config", "user.email", "motehalo-test@example.com")
	}
	for name, content := range map[string]string{"version.properties": "version=0.1.0\n", "other.txt": "a\n"} {
		if err := os.WriteFile(filepath.Join(work, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGitForTest(t, work, "add", "-A")
	runGitForTest(t, work, "commit", "-q", "-m", "init")
	runGitForTest(t, work, "push", "-q", "origin", "HEAD")
	return work, remote
}

func TestSyncReleaseBumpToRemoteCommitsOnlyBumpFilesAndPushes(t *testing.T) {
	// 显式屏蔽宿主全局 Git 配置，确保在无 ~/.gitconfig 的 CI Runner 上行为完全一致。
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "empty.gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	work, remote := initTestGitRepoPair(t, true)

	// 模拟封版改动 + 无关未提交改动
	if err := os.WriteFile(filepath.Join(work, "version.properties"), []byte("version=0.1.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "other.txt"), []byte("dirty\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sha, err := syncReleaseBumpToRemote(work, "0.1.1")
	if err != nil {
		t.Fatalf("syncReleaseBumpToRemote: %v", err)
	}
	branch := runGitForTest(t, work, "rev-parse", "--abbrev-ref", "HEAD")
	if got := runGitForTest(t, remote, "rev-parse", branch); got != sha {
		t.Fatalf("远端 %s = %s, want %s", branch, got, sha)
	}
	if msg := runGitForTest(t, work, "log", "-1", "--format=%s"); msg != "chore(release): bump version to v0.1.1" {
		t.Fatalf("提交信息 = %q", msg)
	}
	if status := runGitForTest(t, work, "status", "--short"); status != "M other.txt" {
		t.Fatalf("无关改动不应被提交, status = %q", status)
	}
}

func TestSyncAndPushReleaseAtomicPushesBranchAndTagAndGuardsDirtyTree(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "empty.gitconfig"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	work, remote := initTestGitRepoPair(t, true)
	if err := os.WriteFile(filepath.Join(work, "version.properties"), []byte("version=0.1.2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "other.txt"), []byte("dirty-feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// allowDirty=false 必须拦截非封版脏文件
	if _, err := syncAndPushReleaseAtomic(work, "0.1.2", "v0.1.2", true, false, true); err == nil {
		t.Fatalf("预期存在未提交业务改动时应被拦截")
	}

	// 恢复 other.txt 后，仅存在封版文件改动时应原子推送分支 + Tag 到同一 SHA
	if err := os.WriteFile(filepath.Join(work, "other.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sha, err := syncAndPushReleaseAtomic(work, "0.1.2", "v0.1.2", true, false, true)
	if err != nil {
		t.Fatalf("syncAndPushReleaseAtomic: %v", err)
	}
	branch := runGitForTest(t, work, "rev-parse", "--abbrev-ref", "HEAD")
	if got := runGitForTest(t, remote, "rev-parse", branch); got != sha {
		t.Fatalf("远端分支 %s = %s, want %s", branch, got, sha)
	}
	if gotTag := runGitForTest(t, remote, "rev-parse", "refs/tags/v0.1.2"); gotTag != sha {
		t.Fatalf("远端标签 v0.1.2 = %s, want %s", gotTag, sha)
	}
}
