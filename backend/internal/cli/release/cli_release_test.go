package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildReleaseBodyMinimalAndCIProvenance(t *testing.T) {
	body := buildReleaseBodyWithCI("- 新增自动更新", ciProvenanceInfo{})
	if !strings.Contains(body, "### 更新内容\n- 新增自动更新") {
		t.Fatalf("release body missing notes:\n%s", body)
	}
	for _, forbidden := range []string{"### 更新策略", "### 校验信息", "<!-- motehalo_release:"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("release body should not contain %q:\n%s", forbidden, body)
		}
	}

	ciBody := buildReleaseBodyWithCI("- 接入 DPAPI 与公开 CI", ciProvenanceInfo{
		Enabled:    true,
		ServerURL:  "https://github.com",
		Repository: "xdd666t/MoteHalo",
		CommitSHA:  "0123456789abcdef0123456789abcdef01234567",
		RunID:      "987654321",
	})
	for _, want := range []string{
		"### 公开构建与溯源验证",
		"Windows / macOS / Linux",
		"SHA256SUMS.txt",
		"https://github.com/xdd666t/MoteHalo/commit/0123456789abcdef0123456789abcdef01234567",
		"https://github.com/xdd666t/MoteHalo/actions/runs/987654321",
		"gh attestation verify <安装包文件> --repo xdd666t/MoteHalo",
	} {
		if !strings.Contains(ciBody, want) {
			t.Fatalf("CI release body missing %q:\n%s", want, ciBody)
		}
	}
	for _, forbidden := range []string{"### 更新策略", "### 校验信息", "<!-- motehalo_release:"} {
		if strings.Contains(ciBody, forbidden) {
			t.Fatalf("CI release body should not contain %q:\n%s", forbidden, ciBody)
		}
	}

	sumsPath := filepath.Join(t.TempDir(), "SHA256SUMS.txt")
	if err := writeSHA256SumsFile(sumsPath, []ReleaseAssetMeta{
		{Name: "MoteHalo-Setup-0.1.27.exe", SHA256: strings.Repeat("A", 64)},
		{Name: "SHA256SUMS.txt", SHA256: strings.Repeat("f", 64)},
	}); err != nil {
		t.Fatalf("writeSHA256SumsFile failed: %v", err)
	}
	sumsRaw, err := os.ReadFile(sumsPath)
	if err != nil {
		t.Fatalf("read SHA256SUMS.txt failed: %v", err)
	}
	wantLine := strings.Repeat("a", 64) + "  MoteHalo-Setup-0.1.27.exe\n"
	if string(sumsRaw) != wantLine {
		t.Fatalf("unexpected SHA256SUMS.txt:\ngot:  %q\nwant: %q", string(sumsRaw), wantLine)
	}
}
