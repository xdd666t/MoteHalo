package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"mote/backend/internal/cli/arch"
	"mote/backend/internal/cli/cliutil"
	"mote/backend/internal/cli/mcp"
	"mote/backend/internal/cli/release"
	"mote/backend/internal/cli/usercmd"
)

func main() {
	os.Exit(execute(os.Args[1:]))
}

func execute(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printUsage()
		return 0
	}

	// 用户态自动化与本机 MCP 命令（无需位于源码仓库内）
	switch args[0] {
	case "doctor":
		return usercmd.RunDoctorCommand(args[1:], os.Stdout, os.Stderr)
	case "account":
		return usercmd.RunAccountCommand(args[1:], os.Stdout, os.Stderr)
	case "mcp":
		return mcp.RunMCPCommand(args[1:], os.Stdin, os.Stdout, os.Stderr)
	}

	if len(args) < 2 {
		fmt.Fprintf(os.Stderr, "[mote-cli] 缺少子命令，当前参数: %v\n", args)
		printUsage()
		return 2
	}

	group, sub := args[0], args[1]
	subArgs := args[2:]
	if group == "release" && sub == "ship" {
		subArgs = normalizeShipCompatArgs(subArgs)
	}
	flags := cliutil.ParseArgsFlexible(subArgs, cliValueFlags())

	repoRoot, err := cliutil.FindRepoRoot(flags.Strings["repo-root"])
	if err != nil {
		fmt.Fprintf(os.Stderr, "[mote-cli] %v\n", err)
		return 1
	}

	switch group {
	case "arch":
		return runArchCommand(repoRoot, sub, flags)
	case "changelog":
		return runChangelogCommand(repoRoot, sub, flags)
	case "windows":
		return runWindowsCommand(repoRoot, sub, flags)
	case "macos", "linux":
		return runUnixCommand(repoRoot, group, sub, flags)
	case "release":
		return runReleaseCommand(repoRoot, sub, flags)
	default:
		return unknownCommand(group, sub)
	}
}

func cliValueFlags() map[string]bool {
	return map[string]bool{
		"repo-root": true, "root": true, "feature": true, "scope": true, "base": true,
		"version": true, "tag": true, "release-name": true, "repo-owner": true, "repo-name": true,
		"token": true, "installer-path": true, "notes": true, "compression": true, "arch": true,
		"archs": true, "target": true, "targets": true, "dir": true, "out": true, "out-dir": true,
		"ref": true, "release-id": true, "upload-url": true, "checksums": true,
		"checksums-out": true, "manifest-dir": true, "expected-count": true, "concurrency": true,
		"github-output": true, "days": true, "top": true, "max-commits": true,
	}
}

func unknownCommand(group, sub string) int {
	fmt.Fprintf(os.Stderr, "[mote-cli] 未知命令: %s %s\n", group, sub)
	printUsage()
	return 2
}

func runArchCommand(repoRoot, sub string, flags cliutil.ParsedFlags) int {
	switch sub {
	case "gen-rpc":
		written, err := arch.GenerateRPCContracts(repoRoot, flags.Strings["feature"])
		if err != nil {
			fmt.Fprintf(os.Stderr, "[arch gen-rpc] 失败: %v\n", err)
			return 1
		}
		fmt.Printf("[arch gen-rpc] 已同步生成 %d 份 RPC 契约文件\n", len(written))
		return 0
	case "gen-trace":
		written, err := arch.GenerateTraceContracts(repoRoot, flags.Strings["feature"])
		if err != nil {
			fmt.Fprintf(os.Stderr, "[arch gen-trace] 失败: %v\n", err)
			return 1
		}
		fmt.Printf("[arch gen-trace] 已同步生成 %d 份 OperationTrace 契约文件\n", len(written))
		return 0
	case "gen-openapi":
		written, err := arch.GenerateOpenAPISchemas(repoRoot, flags.Strings["feature"])
		if err != nil {
			fmt.Fprintf(os.Stderr, "[arch gen-openapi] 失败: %v\n", err)
			return 1
		}
		fmt.Printf("[arch gen-openapi] 已同步生成 %d 份 OpenAPI 3.1 契约文件\n", len(written))
		return 0
	case "gen-contracts":
		rpcFiles, err := arch.GenerateRPCContracts(repoRoot, flags.Strings["feature"])
		if err != nil {
			fmt.Fprintf(os.Stderr, "[arch gen-contracts] RPC 生成失败: %v\n", err)
			return 1
		}
		traceFiles, err := arch.GenerateTraceContracts(repoRoot, flags.Strings["feature"])
		if err != nil {
			fmt.Fprintf(os.Stderr, "[arch gen-contracts] Trace 生成失败: %v\n", err)
			return 1
		}
		openapiFiles, err := arch.GenerateOpenAPISchemas(repoRoot, flags.Strings["feature"])
		if err != nil {
			fmt.Fprintf(os.Stderr, "[arch gen-contracts] OpenAPI 生成失败: %v\n", err)
			return 1
		}
		fmt.Printf("[arch gen-contracts] 已同步生成 %d 份 RPC、%d 份 OperationTrace 与 %d 份 OpenAPI 3.1 契约\n", len(rpcFiles), len(traceFiles), len(openapiFiles))
		return 0
	case "check":
		return arch.RunArchCheckWithOptions(repoRoot, arch.ArchCheckOptions{
			Scope: flags.Strings["scope"],
			Base:  flags.Strings["base"],
			JSON:  flags.Bools["json"],
		})
	case "audit":
		days, _ := strconv.Atoi(flags.Strings["days"])
		top, _ := strconv.Atoi(flags.Strings["top"])
		maxCommits, _ := strconv.Atoi(flags.Strings["max-commits"])
		return arch.RunAudit(repoRoot, arch.ArchAuditOptions{
			Days:       days,
			MaxCommits: maxCommits,
			Top:        top,
			JSON:       flags.Bools["json"],
		})
	case "test-feature":
		target := flags.Strings["feature"]
		if target == "" && len(flags.Positionals) > 0 {
			target = flags.Positionals[0]
		}
		return arch.RunTestFeature(repoRoot, target)
	case "tighten-ratchet":
		return arch.RunTightenQualityRatchet(repoRoot)
	case "check-ratchet-monotonic":
		return arch.RunCheckRatchetMonotonic(repoRoot, flags.Strings["base"])
	default:
		return unknownCommand("arch", sub)
	}
}

func runChangelogCommand(repoRoot, sub string, flags cliutil.ParsedFlags) int {
	switch sub {
	case "next-version":
		return release.PrintNextVersion(repoRoot)
	case "add":
		return release.RecordChangelogEntries(repoRoot, flags.Positionals)
	case "bump":
		_, code := release.BumpReleaseVersion(repoRoot, flags.Strings["notes"])
		return code
	case "check":
		return release.ValidateChangelogConsistency(repoRoot)
	case "normalize":
		return release.NormalizeChangelogCommand(repoRoot)
	default:
		return unknownCommand("changelog", sub)
	}
}

func windowsBuildOpts(flags cliutil.ParsedFlags) release.WindowsBuildOptions {
	return release.WindowsBuildOptions{
		SkipTests:   flags.Bools["skip-tests"],
		SkipWeb:     flags.Bools["skip-web"],
		SkipBuild:   flags.Bools["skip-build"],
		ForceWeb:    flags.Bools["force-web"] || flags.Bools["no-cache"],
		Compression: flags.Strings["compression"],
	}
}

func runWindowsCommand(repoRoot, sub string, flags cliutil.ParsedFlags) int {
	switch sub {
	case "generate-icon":
		return release.GenerateAppIcon(repoRoot)
	case "stop-processes":
		return release.StopMoteProcesses(flags.Strings["root"])
	case "build-exe":
		return release.BuildWindowsExeWithOptions(repoRoot, windowsBuildOpts(flags))
	case "build-installer":
		return release.BuildWindowsInstaller(repoRoot, windowsBuildOpts(flags))
	case "build-portable":
		return release.BuildWindowsPortable(repoRoot, windowsBuildOpts(flags), flags.Bools["skip-build"])
	case "package-all":
		return release.PackageWindowsAllCommand(
			repoRoot, flags.Strings["version"], flags.Strings["compression"],
			flags.Bools["force-update"], flags.Bools["skip-web"], flags.Bools["skip-build"], flags.Bools["skip-tests"],
		)
	default:
		return unknownCommand("windows", sub)
	}
}

func unixBuildOpts(flags cliutil.ParsedFlags) release.UnixBuildOptions {
	return release.UnixBuildOptions{
		Arch:      flags.Strings["arch"],
		SkipWeb:   flags.Bools["skip-web"],
		SkipBuild: flags.Bools["skip-build"],
		SkipTarGz: flags.Bools["skip-tar"],
		ForceWeb:  flags.Bools["force-web"] || flags.Bools["no-cache"],
	}
}

func runUnixCommand(repoRoot, group, sub string, flags cliutil.ParsedFlags) int {
	switch group + ":" + sub {
	case "macos:build-app":
		return release.BuildMacOSApp(repoRoot, unixBuildOpts(flags))
	case "macos:build-dmg":
		return release.BuildMacOSDMG(repoRoot, unixBuildOpts(flags))
	case "macos:package-all":
		return release.PackageMacOSAllCommand(repoRoot, flags.Strings["archs"], flags.Strings["version"], flags.Bools["force-update"], flags.Bools["skip-web"], flags.Bools["skip-build"])
	case "linux:build-bin":
		return release.BuildLinuxBin(repoRoot, unixBuildOpts(flags))
	case "linux:build-deb":
		return release.BuildLinuxDeb(repoRoot, unixBuildOpts(flags))
	case "linux:build-rpm":
		return release.BuildLinuxRPM(repoRoot, unixBuildOpts(flags))
	case "linux:build-appimage":
		return release.BuildLinuxAppImage(repoRoot, unixBuildOpts(flags))
	case "linux:package-all":
		return release.PackageLinuxAllCommand(repoRoot, flags.Strings["archs"], flags.Strings["version"], flags.Bools["force-update"], flags.Bools["skip-web"], flags.Bools["skip-build"])
	default:
		return unknownCommand(group, sub)
	}
}

func runReleaseCommand(repoRoot, sub string, flags cliutil.ParsedFlags) int {
	switch sub {
	case "keygen":
		return release.GenerateMygoUpdateKeypair(repoRoot, flags.Bools["force"])
	case "cross-compile":
		conc, _ := strconv.Atoi(flags.Strings["concurrency"])
		return release.CrossCompileReleaseCommand(repoRoot, release.CrossCompileReleaseOptions{
			Version: flags.Strings["version"], Targets: flags.Strings["targets"],
			OutDir: flags.Strings["out-dir"], Concurrency: conc,
		})
	case "ship":
		return release.ShipCloudRelease(repoRoot, release.ShipCloudReleaseOptions{
			Bump: flags.Bools["bump"] || flags.Bools["bump-version"], DryRun: flags.Bools["dry-run"],
			Draft: flags.Bools["draft"], Prerelease: flags.Bools["prerelease"],
			ForceUpdate: flags.Bools["force-update"], AllowDirty: flags.Bools["allow-dirty"],
			NoPush: flags.Bools["no-push"], Dispatch: flags.Bools["dispatch"], Watch: flags.Bools["watch"],
			Notes: flags.Strings["notes"], Ref: flags.Strings["ref"],
			RepoOwner: flags.Strings["repo-owner"], RepoName: flags.Strings["repo-name"], Token: flags.Strings["token"],
		})
	case "prepare":
		ghOut := flags.Strings["github-output"]
		if ghOut == "" {
			ghOut = os.Getenv("GITHUB_OUTPUT")
		}
		return release.PrepareReleaseCommand(repoRoot, release.PrepareReleaseOptions{
			Version: flags.Strings["version"], Tag: flags.Strings["tag"],
			RepoOwner: flags.Strings["repo-owner"], RepoName: flags.Strings["repo-name"],
			Token: flags.Strings["token"], Draft: flags.Bools["draft"], Prerelease: flags.Bools["prerelease"],
			DryRun: flags.Bools["dry-run"], RequireUpdaterKey: flags.Bools["require-updater-key"], GitHubOutputPath: ghOut,
		})
	case "upload-assets":
		relID, _ := strconv.ParseInt(flags.Strings["release-id"], 10, 64)
		return release.UploadAssetsCommand(repoRoot, release.UploadAssetsOptions{
			ReleaseID: relID, UploadURL: flags.Strings["upload-url"],
			RepoOwner: flags.Strings["repo-owner"], RepoName: flags.Strings["repo-name"],
			Token: flags.Strings["token"], ChecksumsOut: flags.Strings["checksums-out"],
			DryRun: flags.Bools["dry-run"], Overwrite: flags.Bools["overwrite-existing"] || flags.Bools["clobber"],
			Files: flags.Positionals,
		})
	case "atomic-publish":
		relID, _ := strconv.ParseInt(flags.Strings["release-id"], 10, 64)
		expectedCount, _ := strconv.Atoi(flags.Strings["expected-count"])
		return release.AtomicPublishCommand(repoRoot, release.AtomicPublishOptions{
			Version: flags.Strings["version"], ReleaseID: relID, UploadURL: flags.Strings["upload-url"],
			RepoOwner: flags.Strings["repo-owner"], RepoName: flags.Strings["repo-name"], Token: flags.Strings["token"],
			ChecksumsGlob: flags.Strings["checksums"], ManifestDir: flags.Strings["manifest-dir"],
			OutDir: flags.Strings["out-dir"], ExpectedCount: expectedCount, Publish: flags.Bools["publish"],
			KeepDraft: flags.Bools["keep-draft"] || flags.Bools["draft"], Prerelease: flags.Bools["prerelease"], DryRun: flags.Bools["dry-run"],
		})
	case "build-update-bundle":
		return release.BuildUpdateBundleCommand(repoRoot, flags.Strings["target"], flags.Strings["version"], flags.Strings["notes"], flags.Bools["force-update"])
	case "finalize-manifests":
		return release.FinalizeReleaseManifests(repoRoot, flags.Strings["dir"], flags.Strings["version"])
	case "build-and-package":
		return release.BuildAndPackageRelease(repoRoot, windowsBuildOpts(flags))
	case "publish-release":
		return release.PublishGitHubRelease(repoRoot, release.PublishReleaseOptions{
			Version: flags.Strings["version"], Tag: flags.Strings["tag"], ReleaseName: flags.Strings["release-name"],
			RepoOwner: flags.Strings["repo-owner"], RepoName: flags.Strings["repo-name"], Token: flags.Strings["token"],
			InstallerPath: flags.Strings["installer-path"], Notes: flags.Strings["notes"],
			ForceUpdate: flags.Bools["force-update"], Draft: flags.Bools["draft"], Prerelease: flags.Bools["prerelease"],
			OverwriteExisting: flags.Bools["overwrite-existing"], DryRun: flags.Bools["dry-run"],
			BumpVersion: (flags.Bools["bump-version"] || flags.Bools["bump"]) && !flags.Bools["no-bump"],
			Rebuild: flags.Bools["rebuild"] || flags.Bools["force-build"], SkipTests: flags.Bools["skip-tests"],
			SkipWeb: flags.Bools["skip-web"], SkipBuild: flags.Bools["skip-build"],
			ForceWeb: flags.Bools["force-web"] || flags.Bools["no-cache"], Compression: flags.Strings["compression"],
		})
	default:
		return unknownCommand("release", sub)
	}
}

func printUsage() {
	fmt.Println(`Mote Unified Go CLI

用法:
  go -C backend run ./cmd/mote-cli <group> <command> [options]

支持的领域与命令:
  doctor      [--data-dir <dir>] [--json]                                         检查本机 Mote 后台连通性与账号概览
  account     platforms | list <platform> | quota <platform> <id> [--refresh] | switch <platform> <id> [--target <v>]
  mcp         serve [--data-dir <dir>]                                            启动本机 stdio MCP Server（零外部依赖）
  arch        gen-rpc [--feature <id>] | gen-trace [--feature <id>] | gen-contracts [--feature <id>] | check [--scope <id>] [--base <ref>] [--json] | audit [--days <n>] [--top <n>] [--json] | test-feature <id> | tighten-ratchet | check-ratchet-monotonic [--base <ref>]
  changelog   next-version | add <entry>... | bump [--notes <text>] | check | normalize
  windows     generate-icon | stop-processes [--root <dir>] | build-exe [--skip-tests] [--skip-web] [--skip-build] | build-installer [--skip-web] [--skip-build] [--compression fast|normal|max] | build-portable [--skip-build] | package-all [--skip-web] [--skip-build]
  macos       build-app [--arch arm64|amd64] [--skip-web] [--skip-build] | build-dmg [--arch arm64|amd64] [--skip-web] [--skip-build] | package-all [--archs arm64,amd64] [--skip-web] [--skip-build]
  linux       build-bin [--arch amd64|arm64] [--skip-web] [--skip-build] | build-deb | build-rpm | build-appimage | package-all [--archs amd64,arm64] [--skip-web] [--skip-build]
  release     keygen [--force] | ship [--bump] [--watch] [--dry-run] [--draft] [--prerelease] [--force-update] [--allow-dirty] [--dispatch] | cross-compile [--targets ...] | prepare | upload-assets | atomic-publish | build-and-package | publish-release`)
}

// normalizeShipCompatArgs 兼容原有 PowerShell 风格单横杠参数（如 -Bump / -DryRun / -AllowDirty），保障双击脚本零迁移成本。
func normalizeShipCompatArgs(args []string) []string {
	compat := map[string]string{
		"-bump": "--bump", "-dryrun": "--dry-run", "-draft": "--draft", "-prerelease": "--prerelease",
		"-forceupdate": "--force-update", "-allowdirty": "--allow-dirty", "-nopush": "--no-push",
		"-watch": "--watch", "-dispatch": "--dispatch", "-notes": "--notes", "-ref": "--ref",
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		lower := strings.ToLower(strings.TrimSpace(a))
		if lower == "-tag" {
			continue
		}
		if mapped, ok := compat[lower]; ok {
			out = append(out, mapped)
			continue
		}
		out = append(out, a)
	}
	return out
}
