package arch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"motehalo/backend/internal/cli/arch/quality"
	"motehalo/backend/internal/cli/arch/report"
	"motehalo/backend/internal/cli/cliutil"
)

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir failed: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write failed: %v", err)
	}
}

func TestGoBoundariesCatchAllLayeredViolations(t *testing.T) {
	root := t.TempDir()
	mustWriteFile(t, filepath.Join(root, "feature", "codex", "bad_app.go"), `package codex
import _ "motehalo/backend/internal/app/desktopipc"
`)
	mustWriteFile(t, filepath.Join(root, "feature", "cursor", "bad_peer.go"), `package cursor
import _ "motehalo/backend/internal/feature/codex"
`)
	mustWriteFile(t, filepath.Join(root, "feature", "kiro", "bad_store.go"), `package kiro
import _ "motehalo/backend/internal/ai/store"
`)
	mustWriteFile(t, filepath.Join(root, "app", "desktopipc", "bad_feat.go"), `package desktopipc
import _ "motehalo/backend/internal/feature/codex"
`)
	mustWriteFile(t, filepath.Join(root, "app", "background", "bad_host.go"), `package background
import _ "motehalo/backend/internal/desktophost"
`)
	mustWriteFile(t, filepath.Join(root, "core", "persistence", "leak.go"), `package persistence
const leakedKey = "ai.tab_filter_demo"
`)
	mustWriteFile(t, filepath.Join(root, "desktophost", "bad_feat.go"), `package desktophost
import _ "motehalo/backend/internal/feature/codex"
`)

	errs := checkGoBoundariesAndLineCaps(root)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"feature/ 禁止反向依赖 app/ 装配层",
		"禁止 feature 横向互引",
		"feature/ 禁止直接导入受限 ai/store 内核子包",
		"app/desktopipc 禁止依赖 feature、ai 或 desktophost",
		"app/background 禁止依赖 desktophost 或 mygo",
		"core/persistence 禁止硬编码业务模块轨迹键",
		"desktophost/ 禁止直接依赖 feature/* 或 ai/*",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected Go violation containing %q, got:\n%s", want, joined)
		}
	}
}

func TestWebBoundariesCatchAllEscapeAndIsolationViolations(t *testing.T) {
	repoRoot := t.TempDir()
	pkgs := filepath.Join(repoRoot, "web", "packages")
	mustWriteFile(t, filepath.Join(pkgs, "desktop-app", "package.json"), `{"name":"@motehalo/desktop-app"}`)

	// 1. feature 反向导入 app-shell + 深层穿透 + 相对路径越狱 + 动态 import 跨包 + 跨模块 RPC + 已清退 fe-smart-dialog + 绕过 design-system 直连 radix/sonner
	mustWriteFile(t, filepath.Join(pkgs, "feature", "freebies-ui", "src", "bad.ts"), `
import { ShellPage } from "@motehalo/app-shell";
import { x } from "@motehalo/feature-systools-ui/src/secret";
import { y } from "../../../systools-ui/src/leak";
import { SmartDialog } from "fe-smart-dialog/react";
import * as Popover from "@radix-ui/react-popover";
import { toast } from "sonner";
const z = () => import("@motehalo/feature-codex-ui");
export const callOther = (backend: any) => backend.call("ai.getOverview", {});
void ShellPage; void x; void y; void z; void SmartDialog; void Popover; void toast;
`)

	// 2. domain 单引号导入 react / sonner / radix / react-query 与导入 feature
	mustWriteFile(t, filepath.Join(pkgs, "domain", "src", "bad_domain.ts"), `
import React from 'react';
import { toast } from 'sonner';
import * as Dialog from '@radix-ui/react-dialog';
import { useQuery } from '@tanstack/react-query';
import { createStore } from 'zustand/vanilla';
import { FreebiesPage } from '@motehalo/feature-freebies-ui';
void React; void toast; void Dialog; void useQuery; void createStore; void FreebiesPage;
`)

	// 3. core 向上依赖 domain
	mustWriteFile(t, filepath.Join(pkgs, "core", "foundation", "src", "bad_core.ts"), `
import type { AppSettings } from "@motehalo/domain";
export type Bad = AppSettings;
`)

	// 4. 单文件超 800 行硬上限 -> 零豁免阻断
	mustWriteFile(t, filepath.Join(pkgs, "feature", "systools-ui", "src", "too_long.ts"), strings.Repeat("export const a = 1;\n", 801))

	// 5. 启用 exports 边界的包导入未声明 npm 幽灵依赖 -> 阻断
	mustWriteFile(t, filepath.Join(pkgs, "feature", "systools-ui", "package.json"), `{
  "name": "@motehalo/feature-systools-ui",
  "exports": { ".": "./src/index.ts" },
  "dependencies": { "@motehalo/core-foundation": "workspace:*" }
}`)
	mustWriteFile(t, filepath.Join(pkgs, "feature", "systools-ui", "src", "ghost.ts"), `
import ghost from "ghost-undeclared-lib";
import fs from "node:fs";
export const g = ghost;
void fs;
`)

	errs := checkWebBoundaries(repoRoot, pkgs)
	joined := strings.Join(errs, "\n")
	for _, want := range []string{
		"feature/* 禁止反向依赖壳层",
		"禁止绕过 index.ts 深层穿透导入内部路径",
		"禁止引入已清退的 fe-smart-dialog",
		"禁止绕过 @motehalo/core-design-system 直连底层 UI 基元 (feature/freebies-ui/src/bad.ts -> @radix-ui/react-popover)",
		"禁止绕过 @motehalo/core-design-system 直连底层 UI 基元 (feature/freebies-ui/src/bad.ts -> sonner)",
		"禁止相对路径越狱跨包导入",
		"禁止前端 feature 跨包直连",
		"禁止模块 freebies-ui 跨模块调用 ai.* RPC/事件",
		"domain 包禁止导入 UI/React 框架依赖 (domain/src/bad_domain.ts -> react)",
		"domain 包禁止导入 UI/React 框架依赖 (domain/src/bad_domain.ts -> sonner)",
		"domain 包禁止导入 UI/React 框架依赖 (domain/src/bad_domain.ts -> @radix-ui/react-dialog)",
		"domain 包禁止导入 UI/React 框架依赖 (domain/src/bad_domain.ts -> @tanstack/react-query)",
		"domain 包禁止向上依赖",
		"core/* 禁止向上依赖",
		"Web 单文件超行数上限 (801 > 800)",
		"禁止幽灵依赖：包 feature/systools-ui 的 package.json 未声明 ghost-undeclared-lib",
		"禁止渲染层导入 node:* 原生模块 (feature/systools-ui/src/ghost.ts -> node:fs)",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected Web violation containing %q, got:\n%s", want, joined)
		}
	}
}

func TestAIMicrokernelDAGAndZeroPlatformLeakGate(t *testing.T) {
	// 1. Go AI 微内核 DAG + 零平台泄露门禁
	goRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(goRoot, "ai", "spi", "bad_up.go"), `package spi
import _ "motehalo/backend/internal/ai/hostenv"
`)
	mustWriteFile(t, filepath.Join(goRoot, "ai", "tray", "bad_runtime.go"), `package tray
import _ "motehalo/backend/internal/ai/runtime"
`)
	mustWriteFile(t, filepath.Join(goRoot, "ai", "store", "leak.go"), `package store
func check(p string) bool { return p == "cursor" || isCodexMode(p) }
func isCodexMode(string) bool { return false }
`)
	mustWriteFile(t, filepath.Join(goRoot, "desktophost", "ok_cursor_var.go"), `package desktophost
func layout() int { cursor := 8; return cursor }
`)
	mustWriteFile(t, filepath.Join(goRoot, "desktophost", "leak.go"), `package desktophost
const badPlatform = "antigravity"
`)

	goErrs := checkGoBoundariesAndLineCaps(goRoot)
	goJoined := strings.Join(goErrs, "\n")
	for _, want := range []string{
		"违反 ai/ 微内核单向 DAG (ai/spi/bad_up.go [spi] -> motehalo/backend/internal/ai/hostenv [hostenv])",
		"违反 ai/ 微内核单向 DAG (ai/tray/bad_runtime.go [tray] -> motehalo/backend/internal/ai/runtime [runtime])",
		`零平台泄露门禁拦截 [literal]: ai/store/leak.go 禁止硬编码具体 AI 平台 (cursor="cursor")`,
		`零平台泄露门禁拦截 [ident]: ai/store/leak.go 禁止硬编码具体 AI 平台 (codex in isCodexMode)`,
		`零平台泄露门禁拦截 [literal]: desktophost/leak.go 禁止硬编码具体 AI 平台 (antigravity="antigravity")`,
	} {
		if !strings.Contains(goJoined, want) {
			t.Fatalf("expected Go AI microkernel/leak violation %q, got:\n%s", want, goJoined)
		}
	}
	if strings.Contains(goJoined, "ok_cursor_var.go") {
		t.Fatalf("layout variable cursor must not false-positive zero-platform-leak gate, got:\n%s", goJoined)
	}

	// 2. Web AI 共享包 DAG + 零平台泄露门禁 + 禁用旧版 @motehalo/aihub-*
	webRepo := t.TempDir()
	pkgs := filepath.Join(webRepo, "web", "packages")
	mustWriteFile(t, filepath.Join(pkgs, "desktop-app", "package.json"), `{"name":"@motehalo/desktop-app"}`)
	mustWriteFile(t, filepath.Join(pkgs, "ai", "usage", "src", "bad.ts"), `
import { x } from "@motehalo/ai-workbench";
import { y } from "@motehalo/feature-codex-ui";
export const badCall = (backend: any) => backend.call("systools.scan", {});
void x; void y;
`)
	mustWriteFile(t, filepath.Join(pkgs, "feature", "ai-overview-ui", "src", "leak.tsx"), `
export const Bad = ({ p }: { p: string }) => {
  if (p === "cursor" || p === "kiro") return <div className="cursor-pointer">bad</div>;
  return null;
};
`)
	mustWriteFile(t, filepath.Join(pkgs, "feature", "ai-overview-ui", "src", "ok.tsx"), `
export const Ok = () => <button className="cursor-pointer">ok</button>;
`)
	mustWriteFile(t, filepath.Join(pkgs, "feature", "systools-ui", "src", "leak_ai.ts"), `
import { z } from "@motehalo/ai-sdk";
import { old } from "@motehalo/aihub-core";
void z; void old;
`)

	webErrs := checkWebBoundaries(webRepo, pkgs)
	webJoined := strings.Join(webErrs, "\n")
	for _, want := range []string{
		"违反前端 ai/* 子包单向 DAG (ai/usage/src/bad.ts -> @motehalo/ai-workbench)",
		"ai/* 禁止反向依赖壳层或 feature/* (ai/usage/src/bad.ts -> @motehalo/feature-codex-ui)",
		"禁止 ai/usage 跨模块调用 systools.* RPC/事件",
		`零平台泄露门禁拦截 [literal]: feature/ai-overview-ui/src/leak.tsx 禁止硬编码具体 AI 平台 (cursor="cursor")`,
		`零平台泄露门禁拦截 [literal]: feature/ai-overview-ui/src/leak.tsx 禁止硬编码具体 AI 平台 (kiro="kiro")`,
		"禁止越界导入 AI 共享内核包 (feature/systools-ui/src/leak_ai.ts -> @motehalo/ai-sdk)",
		"禁止引入已清退的 @motehalo/aihub-*",
	} {
		if !strings.Contains(webJoined, want) {
			t.Fatalf("expected Web AI DAG/leak violation %q, got:\n%s", want, webJoined)
		}
	}
	if strings.Contains(webJoined, "ok.tsx") {
		t.Fatalf("CSS class cursor-pointer must not false-positive zero-platform-leak gate, got:\n%s", webJoined)
	}
}

func TestAntigravityNoRevProxyRedLineGate(t *testing.T) {
	goRoot := t.TempDir()
	mustWriteFile(t, filepath.Join(goRoot, "feature", "antigravity", "bad_proxy.go"), `package antigravity
const engine = "CLIProxyAPI"
`)
	goErrs := checkGoBoundariesAndLineCaps(goRoot)
	if !strings.Contains(strings.Join(goErrs, "\n"), "Antigravity 反代红线门禁拦截") {
		t.Fatalf("expected Go Antigravity revproxy red-line violation, got: %v", goErrs)
	}

	webRepo := t.TempDir()
	pkgs := filepath.Join(webRepo, "web", "packages")
	mustWriteFile(t, filepath.Join(pkgs, "desktop-app", "package.json"), `{"name":"@motehalo/desktop-app"}`)
	mustWriteFile(t, filepath.Join(pkgs, "feature", "antigravity-ui", "src", "bad.tsx"), `
export const bad = { renderLeadingGridCard: () => null };
`)
	webErrs := checkWebBoundaries(webRepo, pkgs)
	if !strings.Contains(strings.Join(webErrs, "\n"), "Antigravity 反代红线门禁拦截") {
		t.Fatalf("expected Web Antigravity revproxy red-line violation, got: %v", webErrs)
	}
}

func TestScopeBoundariesAndPerFeatureGenerationIsolation(t *testing.T) {
	// 1. 1:1 平台作用域（以 codex 为例）
	if errs := CheckScopeForPaths("codex", []string{
		"backend/internal/feature/codex/plugin.go",
		"web/packages/feature/codex-ui/src/CodexAccountCard.tsx",
	}); len(errs) != 0 {
		t.Fatalf("expected valid codex scope to pass, got: %v", errs)
	}
	if errs := CheckScopeForPaths("codex", []string{
		"backend/internal/feature/codex/plugin.go",
		"backend/internal/feature/cursor/plugin.go",
		"backend/internal/ai/store/store.go",
	}); len(errs) != 2 {
		t.Fatalf("expected 2 scope violations for codex escape, got: %v", errs)
	}

	// 2. ai-core 作用域
	if errs := CheckScopeForPaths("ai-core", []string{
		"backend/internal/ai/spi/plugin.go",
		"web/packages/ai/sdk/src/index.ts",
	}); len(errs) != 0 {
		t.Fatalf("expected valid ai-core scope to pass, got: %v", errs)
	}

	// 3. platform scope 禁止触碰 ai 内核与独立业务模块
	platErrs := CheckScopeForPaths("platform", []string{
		"backend/internal/core/contract/module.go",
		"web/packages/app/shell/src/ShellPage.tsx",
		"web/packages/ai/sdk/src/index.ts",
		"web/packages/feature/codex-ui/src/CodexPage.tsx",
	})
	if len(platErrs) != 2 {
		t.Fatalf("expected 2 platform scope violations, got: %v", platErrs)
	}

	// 4. --feature codex 定向生成契约：仅生成 codex-ui 文件，0 共享文件被触碰
	tmpRepo := t.TempDir()
	written, err := GenerateRPCContracts(tmpRepo, "codex")
	if err != nil {
		t.Fatalf("GenerateRPCContracts(--feature codex) failed: %v", err)
	}
	if len(written) != 1 || !strings.HasSuffix(filepath.ToSlash(written[0]), "web/packages/feature/codex-ui/src/generated/rpcContract.ts") {
		t.Fatalf("expected only codex rpcContract.ts to be generated, got: %v", written)
	}
	if cliutil.FileExists(coreRPCContractPath(tmpRepo)) {
		t.Fatal("scoped --feature generation must not touch shared RpcContractMap.ts")
	}
}

func TestTailwindContentCoverageGuard(t *testing.T) {
	repo := t.TempDir()
	pkgs := filepath.Join(repo, "web", "packages")
	mustWriteFile(t, filepath.Join(pkgs, "desktop-app", "package.json"), `{"name":"@motehalo/desktop-app"}`)
	mustWriteFile(t, filepath.Join(repo, "web", "tailwind.config.ts"), `export default {
  content: [
    "./packages/{core,app,feature}/*/src/**/*.{ts,tsx}",
    "./packages/{domain,desktop-app}/src/**/*.{ts,tsx}",
  ],
};`)
	mustWriteFile(t, filepath.Join(pkgs, "ai", "workbench", "src", "Panel.tsx"), `export const Panel = () => <div className="p-4" />;`)

	errs := checkWebBoundaries(repo, pkgs)
	joined := strings.Join(errs, "\n")
	if !strings.Contains(joined, "web/tailwind.config.ts 的 content 未覆盖组件包 ai/workbench") {
		t.Fatalf("expected tailwind coverage violation for ai/workbench, got:\n%s", joined)
	}
}

func TestOperationTraceGuardrailsCatchAllViolations(t *testing.T) {
	repo := t.TempDir()
	pkgs := filepath.Join(repo, "web", "packages")
	mustWriteFile(t, filepath.Join(pkgs, "desktop-app", "package.json"), `{"name":"@motehalo/desktop-app"}`)
	mustWriteFile(t, filepath.Join(pkgs, "feature", "demo-ui", "src", "Bad.tsx"), `
import { useState } from "react";
export function Bad(traceManager: any) {
  window.localStorage.setItem("raw", "1");
  sessionStorage.getItem("raw2");
  const [activeTab, setActiveTab] = useState("a");
  // @ephemeral-state: modal local draft filter
  const [filter, setFilter] = useState("all");
  traceManager.get("demo.unregistered_key");
  return { activeTab, setActiveTab, filter, setFilter };
}
`)

	errs := checkWebBoundaries(repo, pkgs)
	errs = append(errs, checkOperationTraceUsageAndCoverage(repo)...)
	joined := strings.Join(errs, "\n")

	for _, want := range []string{
		"禁止绕过 OperationTrace 直接读写浏览器 localStorage",
		"禁止绕过 OperationTrace 直接读写浏览器 sessionStorage",
		"疑似未持久化交互态使用裸 useState (activeTab)",
		`前端引用了未在 Go 注册的 OperationTrace 键 "demo.unregistered_key"`,
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected guardrail violation containing %q, got:\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "裸 useState (filter)") {
		t.Fatalf("expected @ephemeral-state comment to exempt filter, got:\n%s", joined)
	}
	if nonPortableErrs := checkNonPortablePathTraceKeys(); len(nonPortableErrs) > 0 {
		t.Fatalf("expected repo non-portable path trace keys to pass check, got: %v", nonPortableErrs)
	}
}

func TestTestQualityGuardrailsCatchHollowAndZeroCoverageTests(t *testing.T) {
	repo := t.TempDir()

	// 1. Go 零覆盖包 + 无断言空测试 + 合法通过辅助函数断言的真实测试
	mustWriteFile(t, filepath.Join(repo, "backend", "internal", "ai", "emptycore", "core.go"), "package emptycore\nfunc Do() {}\n")
	mustWriteFile(t, filepath.Join(repo, "backend", "internal", "feature", "hollowfeat", "feat.go"), "package hollowfeat\nfunc Run() {}\n")
	mustWriteFile(t, filepath.Join(repo, "backend", "internal", "feature", "hollowfeat", "feat_test.go"), `package hollowfeat
import "testing"
func TestDoesNothing(t *testing.T) { Run() }
`)
	mustWriteFile(t, filepath.Join(repo, "backend", "internal", "feature", "goodfeat", "feat.go"), "package goodfeat\nfunc Val() int { return 42 }\n")
	mustWriteFile(t, filepath.Join(repo, "backend", "internal", "feature", "goodfeat", "feat_test.go"), `package goodfeat
import "testing"
func assertEq(t *testing.T, a, b int) { t.Helper(); if a != b { t.Fatalf("want %d got %d", b, a) } }
func TestReal(t *testing.T) { assertEq(t, Val(), 42) }
`)

	// 2. Web 空壳元数据测试 + 仅 1 用例单薄测试 + 合法真实渲染交互测试
	mustWriteFile(t, filepath.Join(repo, "web", "packages", "feature", "shell-ui", "src", "Card.tsx"), "export const Card = () => <div>x</div>;\n")
	mustWriteFile(t, filepath.Join(repo, "web", "packages", "feature", "shell-ui", "src", "__tests__", "shell.test.ts"), `
import { describe, it, expect } from "vitest";
describe("shell", () => { it("id", () => { expect("shell").toBe("shell"); }); });
`)
	mustWriteFile(t, filepath.Join(repo, "web", "packages", "feature", "thin-ui", "src", "Card.tsx"), "export const Card = () => <div>x</div>;\n")
	mustWriteFile(t, filepath.Join(repo, "web", "packages", "feature", "thin-ui", "src", "__tests__", "thin.test.tsx"), `
import { describe, it, expect } from "vitest";
import { render, screen } from "@testing-library/react";
import { Card } from "../Card";
describe("thin", () => { it("renders", () => { render(<Card />); expect(screen.getByText("x")).toBeTruthy(); }); });
`)
	mustWriteFile(t, filepath.Join(repo, "web", "packages", "feature", "good-ui", "src", "Card.tsx"), "export const Card = () => <button>ok</button>;\n")
	mustWriteFile(t, filepath.Join(repo, "web", "packages", "feature", "good-ui", "src", "__tests__", "good.test.tsx"), `
import { describe, it, expect } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { Card } from "../Card";
describe("good", () => {
  it("renders", () => { render(<Card />); expect(screen.getByText("ok")).toBeTruthy(); });
  it("clicks", () => { render(<Card />); fireEvent.click(screen.getByText("ok")); expect(screen.getByText("ok")).toBeTruthy(); });
});
`)

	viols := quality.CheckTestQualityGuardrails(repo)
	var rendered []string
	for _, v := range viols {
		rendered = append(rendered, report.FormatHuman(v))
	}
	joined := strings.Join(rendered, "\n")
	for _, want := range []string{
		"反敷衍测试门禁 [Go 零覆盖黑洞]: ai/emptycore 缺少 *_test.go",
		"反敷衍测试门禁 [Go 无断言空测试]: feature/hollowfeat/feat_test.go 的 TestDoesNothing",
		"反敷衍测试门禁 [Web 空壳元数据测试]: feature/shell-ui",
		"反敷衍测试门禁 [Web 缺少 DOM/交互断言]: feature/shell-ui",
		"反敷衍测试门禁 [Web 单薄敷衍测试]: feature/thin-ui 仅有 1 个用例",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("expected guardrail violation %q, got:\n%s", want, joined)
		}
	}
	for _, forbidden := range []string{"goodfeat", "good-ui"} {
		if strings.Contains(joined, forbidden) {
			t.Fatalf("valid test package %s must not trigger guardrail, got:\n%s", forbidden, joined)
		}
	}
}
