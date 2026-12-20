import "../../locales/zh-CN";
import { t } from "@motehalo/core-i18n";
import {
  resolveDegradeBenchmarkForBatch,
  type DegradeBenchmarkRule,
  type DegradeJsonValue,
} from "./benchmarks";
import { exactJsonEqual, parseExactJson } from "./strictJson";

interface DegradeScoreCheck {
  readonly label: string;
  readonly passed: boolean;
  readonly dimension: "format" | "answer";
  readonly expected?: string;
  readonly actual?: string;
}

export interface DegradeScoreResult {
  readonly status: "passed" | "failed" | "partial" | "invalid" | "tooLong";
  readonly formatPassed: boolean;
  readonly answerStatus: "passed" | "partial" | "failed" | "unavailable" | null;
  readonly passed: number;
  readonly total: number;
  readonly checks: readonly DegradeScoreCheck[];
}

const DEGRADE_GRADING_MAX_CHARS = 64 * 1024;
const MILK_NUMBER_RE = /(?:\*\*)?(\d+(?:\.\d+)?)(?:\*\*)?\s*(?:inches|inch|英寸)/gi;

function evaluateMilk(reply: string): { valid: boolean; checks: DegradeScoreCheck[]; answerValid: boolean } {
  const trimmed = reply.trim().replace(/^[*`\s]+|[*`\s]+$/g, "");
  if (trimmed === "46.24") {
    return {
      valid: true,
      answerValid: true,
      checks: [{ label: t("codex:degrade.scoring.milkLabel"), dimension: "answer", expected: "46.24", actual: "46.24", passed: true }],
    };
  }
  const matches = [...reply.matchAll(MILK_NUMBER_RE)];
  const last = matches.length > 0 ? matches[matches.length - 1]![1] : undefined;
  return {
    valid: Boolean(last),
    answerValid: Boolean(last),
    checks: [
      {
        label: t("codex:degrade.scoring.milkLabelFull"),
        dimension: "answer",
        expected: "46.24",
        actual: last ?? t("codex:degrade.scoring.milkMissing"),
        passed: last === "46.24",
      },
    ],
  };
}

interface RuleEvalOutcome {
  valid: boolean;
  checks: DegradeScoreCheck[];
  formatPassed?: boolean;
  answerValid?: boolean;
}

function evaluateRepeatItems(items: readonly string[], reply: string): RuleEvalOutcome {
  const checks: DegradeScoreCheck[] = items.map((item, idx) => {
    const ok = reply.includes(item);
    return {
      label: t("codex:degrade.scoring.repeatLabel", { index: idx + 1 }),
      dimension: "answer",
      expected: item,
      actual: ok ? t("codex:degrade.scoring.repeatOk") : t("codex:degrade.scoring.repeatFail"),
      passed: ok,
    };
  });
  return { valid: true, formatPassed: true, answerValid: true, checks };
}

function evaluateJsonFields(
  fields: readonly { readonly name: string; readonly value: DegradeJsonValue }[],
  reply: string,
): RuleEvalOutcome {
  let parsed: DegradeJsonValue | undefined;
  try {
    parsed = parseExactJson(reply.trim());
  } catch {
    // 保持格式不符，不强行截断修补
  }
  const obj =
    parsed !== null && typeof parsed === "object" && !Array.isArray(parsed)
      ? (parsed as Record<string, DegradeJsonValue>)
      : undefined;
  const names = fields.map((f) => f.name);
  const formatPassed =
    Boolean(obj) &&
    Object.keys(obj!).length === names.length &&
    names.every((n) => Object.prototype.hasOwnProperty.call(obj, n));
  return {
    valid: formatPassed,
    formatPassed,
    answerValid: Boolean(obj),
    checks: fields.map((f) => ({
      label: t("codex:degrade.scoring.fieldLabel", { name: f.name }),
      dimension: "answer",
      expected: JSON.stringify(f.value),
      actual:
        obj && Object.prototype.hasOwnProperty.call(obj, f.name)
          ? JSON.stringify(obj[f.name])
          : undefined,
      passed: Boolean(obj) && exactJsonEqual(obj![f.name], f.value),
    })),
  };
}

function evaluateJsonSyntax(reply: string): RuleEvalOutcome {
  const stripped = reply.trim().replace(/^```(?:json)?\s*\n?([\s\S]*?)\n?```$/i, "$1").trim();
  let ok = false;
  try {
    JSON.parse(stripped);
    ok = true;
  } catch {
    ok = false;
  }
  return {
    valid: true,
    checks: [{ label: t("codex:degrade.scoring.strictJson"), dimension: "format", passed: ok }],
  };
}

function evaluateBullets(count: number, reply: string): RuleEvalOutcome {
  const actual = String((reply.match(/^[ \t]*\*[^*\r\n][^\r\n]*$|^[ \t]*-[^\r\n]*$/gm) ?? []).length);
  const expected = String(count);
  return {
    valid: true,
    checks: [{ label: t("codex:degrade.scoring.exactBullets", { count }), dimension: "format", expected, actual, passed: actual === expected }],
  };
}

function evaluatePlaceholders(minCount: number, reply: string): RuleEvalOutcome {
  let opened = false;
  let count = 0;
  for (const ch of reply) {
    if (ch === "\n" || ch === "\r") opened = false;
    else if (ch === "[") opened = true;
    else if (ch === "]" && opened) {
      count++;
      opened = false;
    }
  }
  return {
    valid: true,
    checks: [
      {
        label: t("codex:degrade.scoring.minPlaceholders", { count: minCount }),
        dimension: "format",
        expected: String(minCount),
        actual: String(count),
        passed: count >= minCount,
      },
    ],
  };
}

function evaluateChoice(expectedAnswer: string, reply: string): RuleEvalOutcome {
  const matches = [...reply.matchAll(/^Answer:[ \t]*([A-F])[ \t]*\r?$/gim)];
  const valid =
    matches.length === 1 && reply.slice(matches[0]!.index! + matches[0]![0].length).trim() === "";
  const actual = valid ? matches[0]![1]!.toUpperCase() : undefined;
  return {
    valid,
    checks: [
      {
        label: t("codex:degrade.scoring.choiceLabel"),
        dimension: "answer",
        expected: expectedAnswer,
        actual,
        passed: valid && actual === expectedAnswer,
      },
    ],
  };
}

function evaluateBoldInteger(expectedAnswer: string, reply: string): RuleEvalOutcome {
  const match = /\*\*([0-9]{1,6})\*\*\s*[.!]?\s*$/.exec(reply);
  const valid = Boolean(match);
  const actual = match ? String(Number(match[1])) : undefined;
  return {
    valid,
    checks: [
      {
        label: t("codex:degrade.scoring.boldIntLabel"),
        dimension: "answer",
        expected: expectedAnswer,
        actual,
        passed: valid && actual === expectedAnswer,
      },
    ],
  };
}

function evaluateSolution(expectedAnswers: readonly string[], reply: string): RuleEvalOutcome {
  const start = reply.indexOf("<solution>");
  const end = reply.indexOf("</solution>");
  let valid =
    start >= 0 &&
    end > start &&
    start === reply.lastIndexOf("<solution>") &&
    end === reply.lastIndexOf("</solution>") &&
    !reply.slice(end + "</solution>".length).trim();
  const answers = valid
    ? reply
        .slice(start + "<solution>".length, end)
        .split(",")
        .map((w) => w.trim())
    : [];
  valid = valid && answers.length === expectedAnswers.length && answers.every(Boolean);
  const norm = (w: string) => w.toLowerCase().replace(/-/g, " ").replace(/\s+/g, " ").trim();
  return {
    valid,
    checks: expectedAnswers.map((ans, idx) => ({
      label: t("codex:degrade.scoring.solutionLabel", { index: idx + 1 }),
      dimension: "answer",
      expected: ans,
      actual: valid ? answers[idx] : undefined,
      passed: valid && norm(answers[idx]!) === norm(ans),
    })),
  };
}

function evaluateRule(rule: DegradeBenchmarkRule, reply: string): RuleEvalOutcome {
  switch (rule.kind) {
    case "milk4624":
      return evaluateMilk(reply);
    case "repeatItems":
      return evaluateRepeatItems(rule.items, reply);
    case "jsonFields":
      return evaluateJsonFields(rule.fields, reply);
    case "json":
      return evaluateJsonSyntax(reply);
    case "noComma":
      return {
        valid: true,
        checks: [{ label: t("codex:degrade.scoring.noComma"), dimension: "format", passed: !reply.includes(",") }],
      };
    case "bullets":
      return evaluateBullets(rule.count, reply);
    case "placeholders":
      return evaluatePlaceholders(rule.count, reply);
    case "choice":
      return evaluateChoice(rule.answer, reply);
    case "boldInteger":
      return evaluateBoldInteger(rule.answer, reply);
    case "solution":
      return evaluateSolution(rule.answers, reply);
  }
}

export function gradeDegradeReply(
  benchmarkId: string,
  prompt: string,
  reply: string,
): DegradeScoreResult | null {
  const benchmark = resolveDegradeBenchmarkForBatch(benchmarkId, prompt);
  if (!benchmark?.rules || benchmark.rules.length === 0) return null;
  if (reply.length > DEGRADE_GRADING_MAX_CHARS) {
    return {
      status: "tooLong",
      formatPassed: false,
      answerStatus: null,
      passed: 0,
      total: 0,
      checks: [],
    };
  }
  const evaluations = benchmark.rules.map((r) => evaluateRule(r, reply));
  const rawChecks = evaluations.flatMap((e) => e.checks);
  const checks = reply.trim()
    ? rawChecks
    : rawChecks.map((c) => ({ ...c, passed: false }));

  const passed = checks.filter((c) => c.passed).length;
  const status: DegradeScoreResult["status"] = evaluations.some((e) => !e.valid)
    ? "invalid"
    : passed === checks.length
      ? "passed"
      : passed > 0
        ? "partial"
        : "failed";

  const formatChecks = checks.filter((c) => c.dimension === "format");
  const answerChecks = checks.filter((c) => c.dimension === "answer");
  const formatPassed =
    Boolean(reply.trim()) &&
    evaluations.every((e) => e.formatPassed ?? e.valid) &&
    formatChecks.every((c) => c.passed);
  const answerValid = evaluations.every((e) => e.answerValid ?? e.valid);
  const answerPassed = answerChecks.filter((c) => c.passed).length;
  const answerStatus: DegradeScoreResult["answerStatus"] =
    answerChecks.length === 0
      ? null
      : !answerValid
        ? "unavailable"
        : answerPassed === answerChecks.length
          ? "passed"
          : answerPassed > 0
            ? "partial"
            : "failed";

  return {
    status,
    formatPassed,
    answerStatus,
    passed,
    total: checks.length,
    checks,
  };
}
