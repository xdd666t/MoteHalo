import type { I18nResourceTree } from "./runtime";

export interface I18nParityIssue {
  readonly ns: string;
  readonly key: string;
  readonly kind: "missing_en" | "missing_zh" | "empty_en" | "empty_zh" | "placeholder_mismatch";
  readonly detail?: string;
}

const INTERPOLATION_RE = /\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}/g;

function flattenTree(tree: I18nResourceTree, prefix = ""): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(tree)) {
    const key = prefix ? `${prefix}.${k}` : k;
    if (typeof v === "string") {
      out[key] = v;
    } else if (v && typeof v === "object") {
      Object.assign(out, flattenTree(v, key));
    }
  }
  return out;
}

function extractPlaceholders(tpl: string): string {
  const found = new Set<string>();
  INTERPOLATION_RE.lastIndex = 0;
  let match = INTERPOLATION_RE.exec(tpl);
  while (match !== null) {
    found.add(match[1]);
    match = INTERPOLATION_RE.exec(tpl);
  }
  return Array.from(found).sort().join(",");
}

/** 校验单个命名空间的中英词典 key 集合、非空值与 {{var}} 占位符 100% 一致。 */
export function auditI18nParity(
  ns: string,
  zhCN: I18nResourceTree,
  enUS: I18nResourceTree,
): readonly I18nParityIssue[] {
  const zh = flattenTree(zhCN);
  const en = flattenTree(enUS);
  const keys = Array.from(new Set([...Object.keys(zh), ...Object.keys(en)])).sort();
  const issues: I18nParityIssue[] = [];

  for (const key of keys) {
    const hasZh = key in zh;
    const hasEn = key in en;
    if (!hasZh) {
      issues.push({ ns, key, kind: "missing_zh" });
      continue;
    }
    if (!hasEn) {
      issues.push({ ns, key, kind: "missing_en" });
      continue;
    }
    if (!zh[key].trim()) {
      issues.push({ ns, key, kind: "empty_zh" });
    }
    if (!en[key].trim()) {
      issues.push({ ns, key, kind: "empty_en" });
    }
    const zhVars = extractPlaceholders(zh[key]);
    const enVars = extractPlaceholders(en[key]);
    if (zhVars !== enVars) {
      issues.push({
        ns,
        key,
        kind: "placeholder_mismatch",
        detail: `zh={{${zhVars}}} vs en={{${enVars}}}`,
      });
    }
  }
  return issues;
}
