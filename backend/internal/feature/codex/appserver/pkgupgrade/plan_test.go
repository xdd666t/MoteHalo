package pkgupgrade

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"motehalo/backend/internal/core/process"
)

func TestCompareSemver(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"0.15.0", "0.14.9", 1},
		{"v0.14.0", "0.14.0", 0},
		{"0.14.0-beta.1", "0.14.0", -1},
		{"0.14.0+build.1", "0.14.0", 0},
		{"1.0.0", "0.99.99", 1},
		{"invalid", "0.1.0", -1},
	}
	for _, tc := range cases {
		if got := CompareSemver(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareSemver(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestResolveBestPlanPriorityAndBrewCask(t *testing.T) {
	caskRunner := func(_ context.Context, _ string, args []string, _ string, _, _ []string) (process.CaptureResult, error) {
		if len(args) == 3 && args[0] == "list" && args[1] == "--cask" {
			return process.CaptureResult{ExitCode: 0}, nil
		}
		return process.CaptureResult{ExitCode: 1}, nil
	}
	plan := ResolveBestPlan(context.Background(), []string{"scoop", "homebrew", "pnpm"}, caskRunner, true)
	if plan == nil || plan.Display != "brew upgrade --cask codex" {
		t.Fatalf("expected brew cask plan, got %+v", plan)
	}

	npmPlan := ResolveBestPlan(context.Background(), []string{"homebrew", "npm_native", "override", "motehalo_managed"}, caskRunner, true)
	if npmPlan == nil || npmPlan.Display != "npm install -g @openai/codex@latest" {
		t.Fatalf("expected npm global plan, got %+v", npmPlan)
	}

	formulaRunner := func(_ context.Context, _ string, _ []string, _ string, _, _ []string) (process.CaptureResult, error) {
		return process.CaptureResult{ExitCode: 1}, nil
	}
	formulaPlan := BuildPlan(context.Background(), "homebrew", formulaRunner, true)
	if formulaPlan == nil || formulaPlan.Display != "brew upgrade codex" {
		t.Fatalf("expected brew formula plan, got %+v", formulaPlan)
	}

	if none := ResolveBestPlan(context.Background(), []string{"override", "motehalo_managed", "desktop_bundled", "cargo"}, formulaRunner, true); none != nil {
		t.Fatalf("expected nil plan for non-package-managed sources, got %+v", none)
	}
}

func TestConciseErrorAndWaitFresh(t *testing.T) {
	long := strings.Repeat("x", 260)
	got := ConciseError(process.CaptureResult{Stderr: []byte("line1\n" + long + "\n")}, nil)
	if !strings.HasSuffix(got, "...") || len(got) != 223 {
		t.Fatalf("expected truncated 223 chars, got len=%d %q", len(got), got)
	}
	if errOnly := ConciseError(process.CaptureResult{}, errors.New("boom")); errOnly != "boom" {
		t.Fatalf("expected boom, got %q", errOnly)
	}
	now := time.Now()
	if !WaitFresh("1.2.3", now.Add(-time.Minute), false) {
		t.Fatal("expected cache fresh inside TTL")
	}
	if WaitFresh("1.2.3", now.Add(-time.Minute), true) {
		t.Fatal("expected force=true to bypass cache")
	}
	if WaitFresh("1.2.3", now.Add(-10*time.Minute), false) {
		t.Fatal("expected expired cache outside TTL")
	}
}
