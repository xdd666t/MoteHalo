import { showMoteHaloToast } from "@motehalo/core-design-system";
import type { PlatformSnapshot } from "@motehalo/ai-sdk";
import type { CodexDegradeItem } from "../../types";
import type { ModelTraceReport } from "./modeltraceCore";
import type { DegradeScoreResult } from "./scoring";

export const CODEX_DEGRADE_TAG = "降智";

export function hasCodexDegradeTag(tags: readonly string[] | undefined): boolean {
  if (!tags || tags.length === 0) return false;
  return tags.some((t) => t.trim() === CODEX_DEGRADE_TAG);
}

export function isCodexDegradeItemSuspicious(
  item: CodexDegradeItem,
  batchModel: string,
  score: DegradeScoreResult | null,
  traceReport: ModelTraceReport | null,
): boolean {
  if (score && (score.status === "failed" || score.status === "invalid")) {
    return true;
  }
  if (traceReport?.familyPrediction && traceReport.familyPrediction !== "gpt") {
    return true;
  }
  if (
    item.responseModel &&
    batchModel &&
    item.responseModel.trim().toLowerCase() !== batchModel.trim().toLowerCase()
  ) {
    return true;
  }
  return false;
}

export async function applyCodexDegradeTag(
  batchUpdateTags: (
    platform: string,
    ids: readonly string[],
    tags: readonly string[],
    mode: "add" | "remove" | "replace",
  ) => Promise<PlatformSnapshot | null>,
  ids: readonly string[],
  mode: "add" | "remove",
  accountLabel?: string,
): Promise<boolean> {
  const uniqueIds = Array.from(new Set(ids.map((x) => x.trim()).filter(Boolean)));
  if (uniqueIds.length === 0) return false;
  try {
    await batchUpdateTags("codex", uniqueIds, [CODEX_DEGRADE_TAG], mode);
    if (uniqueIds.length === 1 && accountLabel) {
      showMoteHaloToast(
        mode === "add"
          ? `已为 ${accountLabel} 打上「${CODEX_DEGRADE_TAG}」标签`
          : `已清除 ${accountLabel} 的「${CODEX_DEGRADE_TAG}」标签`,
      );
    } else {
      showMoteHaloToast(
        mode === "add"
          ? `已为 ${uniqueIds.length} 个账号打上「${CODEX_DEGRADE_TAG}」标签`
          : `已为 ${uniqueIds.length} 个账号清除「${CODEX_DEGRADE_TAG}」标签`,
      );
    }
    return true;
  } catch (err) {
    showMoteHaloToast(err instanceof Error ? err.message : "更新账号标签失败");
    return false;
  }
}
