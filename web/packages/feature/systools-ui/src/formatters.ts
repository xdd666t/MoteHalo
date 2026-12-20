import "./locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import type { TaskbarSpeedUnit } from "./types";

export function formatSpeed(bytesPerSec: number, unit: TaskbarSpeedUnit): string {
  const safe = Number.isFinite(bytesPerSec) && bytesPerSec > 0 ? bytesPerSec : 0;
  if (unit === "bits") {
    const bps = safe * 8;
    if (bps < 1000) return `${Math.round(bps)} bps`;
    if (bps < 1000 * 1000) {
      const v = bps / 1000;
      return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} Kbps`;
    }
    if (bps < 1000 * 1000 * 1000) {
      const v = bps / (1000 * 1000);
      return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} Mbps`;
    }
    return `${(bps / (1000 * 1000 * 1000)).toFixed(2)} Gbps`;
  }

  if (safe < 1024) return `${Math.round(safe)} B/s`;
  if (safe < 1024 * 1024) {
    const v = safe / 1024;
    return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} KB/s`;
  }
  if (safe < 1024 * 1024 * 1024) {
    const v = safe / (1024 * 1024);
    return `${v >= 100 ? v.toFixed(0) : v.toFixed(1)} MB/s`;
  }
  return `${(safe / (1024 * 1024 * 1024)).toFixed(2)} GB/s`;
}

export function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "-";
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export function formatMemGb(mb: number): string {
  if (!Number.isFinite(mb) || mb <= 0) return "0.0 GB";
  return `${(mb / 1024).toFixed(1)} GB`;
}

export function formatMemMbCompact(mb: number): string {
  if (!Number.isFinite(mb) || mb <= 0) return "0 MB";
  if (mb >= 1024) return `${(mb / 1024).toFixed(2)} GB`;
  return `${Math.round(mb)} MB`;
}

export function formatUptime(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return "--";
  const totalMin = Math.floor(sec / 60);
  const days = Math.floor(totalMin / (60 * 24));
  const hours = Math.floor((totalMin % (60 * 24)) / 60);
  const mins = totalMin % 60;
  if (days > 0) return t("systools:fmt.uptimeDays", { days, hours });
  if (hours > 0) return t("systools:fmt.uptimeHours", { hours, mins });
  return t("systools:fmt.uptimeMins", { mins: Math.max(1, mins) });
}

export function extractBaseName(fullPath: string): string {
  const trimmed = fullPath.trim().replace(/[\\/]+$/, "");
  if (!trimmed) return "";
  const idx = Math.max(trimmed.lastIndexOf("\\"), trimmed.lastIndexOf("/"));
  return idx >= 0 ? trimmed.slice(idx + 1) : trimmed;
}
