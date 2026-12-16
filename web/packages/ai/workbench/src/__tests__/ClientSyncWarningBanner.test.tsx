import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { ClientSyncWarningBanner } from "../components/ClientSyncWarningBanner";

afterEach(() => {
  cleanup();
});

describe("ClientSyncWarningBanner", () => {
  it("renders credential split syncWarning and external rebound action", () => {
    const onAlignAccount = vi.fn();
    const onOpenHistory = vi.fn();
    render(
      <ClientSyncWarningBanner
        client={{
          platform: "alpha",
          displayName: "Alpha",
          detected: true,
          running: true,
          clientExeExists: true,
          diskMatched: true,
          syncWarning: "检测到凭据脑裂：系统凭据为 dsa@gmail.com，桌面回退文件 (jetski) 为 xsg@gmail.com",
          detail: "外部 ACP/CLI 进程: studio64.exe → cli_windows_x64.exe (4个)",
        }}
        externalDrift={{
          platform: "alpha",
          displayName: "Alpha",
          fromAccountId: "acc_xsg",
          fromLabel: "xsg@gmail.com",
          toAccountId: "acc_dsa",
          toLabel: "dsa@gmail.com",
          rebounded: true,
          detail: "外部 ACP/CLI 进程: studio64.exe → cli_windows_x64.exe (4个)",
          detectedAtMs: 1700000000000,
        }}
        privacyMode={false}
        alignTargetId="acc_dsa"
        alignTargetLabel="dsa@gmail.com"
        onAlignAccount={onAlignAccount}
        onOpenHistory={onOpenHistory}
      />,
    );

    const banner = screen.getByTestId("client-sync-warning-banner");
    expect(banner.textContent).toContain("检测到凭据被外部进程回弹");
    expect(banner.textContent).toContain("凭据脑裂");
    expect(banner.textContent).toContain("studio64.exe");

    fireEvent.click(screen.getByTestId("client-sync-align-btn"));
    expect(onAlignAccount).toHaveBeenCalledWith("acc_xsg");

    fireEvent.click(screen.getByTestId("client-sync-history-btn"));
    expect(onOpenHistory).toHaveBeenCalledTimes(1);
  });

  it("returns null when neither syncWarning nor externalDrift is present", () => {
    const { container } = render(
      <ClientSyncWarningBanner
        client={{
          platform: "alpha",
          displayName: "Alpha",
          detected: true,
          running: false,
          clientExeExists: true,
          diskMatched: true,
        }}
        privacyMode={false}
        onOpenHistory={vi.fn()}
      />,
    );
    expect(container.firstChild).toBeNull();
  });
});
