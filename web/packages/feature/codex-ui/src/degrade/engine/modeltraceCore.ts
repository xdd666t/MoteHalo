import "../../locales/zh-CN";
import { t } from "@motehalo/core-i18n";
// ModelTrace 数字指纹评分核心（MIT License, Copyright 2026 xqy2006，按需懒加载 unifiedBank.json）。

const VALUE_MIN = 1;
const VALUE_MAX = 355;
const DIMENSION = VALUE_MAX - VALUE_MIN + 1;
const ALPHA = 0.5;

interface ModelTraceBankModel {
  readonly id: string;
  readonly display_name: string;
  readonly family?: string;
  readonly family_name?: string;
  readonly counts: readonly number[];
}

export interface ModelTraceBank {
  readonly models: readonly ModelTraceBankModel[];
  readonly calibration: Readonly<Record<string, { readonly beta: number; readonly cv_accuracy?: number }>>;
  readonly robust: {
    readonly hellinger: {
      readonly feature_mean: readonly number[];
      readonly feature_scale: readonly number[];
      readonly nuisance_basis?: readonly (readonly number[])[];
      readonly centroids: readonly (readonly number[])[];
    };
    readonly ordered_blocks?: {
      readonly weight?: number;
      readonly feature_mean: readonly number[];
      readonly feature_scale: readonly number[];
      readonly nuisance_basis?: readonly (readonly number[])[];
      readonly centroids: readonly (readonly number[])[];
      readonly environment_centroids: readonly (readonly (readonly number[])[])[];
    };
  };
}

interface ModelTraceCandidateResult {
  readonly model: string;
  readonly displayName: string;
  readonly probability: number;
  readonly conditionalProbability: number;
  readonly profileSimilarity: number;
  readonly score: number;
  readonly family: string;
  readonly familyName: string;
}

interface ModelTraceDiagnostic {
  readonly index: number;
  readonly parsedNumbers: number;
  readonly minimumNumbers: number;
  readonly accepted: boolean;
}

interface ModelTraceFamilyProbability {
  readonly family: string;
  readonly displayName: string;
  readonly probability: number;
}

export interface ModelTraceReport {
  readonly prediction: string;
  readonly predictionName: string;
  readonly probability: number;
  readonly usedOutputs: number;
  readonly results: readonly ModelTraceCandidateResult[];
  readonly diagnostics: readonly ModelTraceDiagnostic[];
  readonly familyPrediction: string;
  readonly familyPredictionName: string;
  readonly familyProbability: number;
  readonly familyProbabilities: readonly ModelTraceFamilyProbability[];
}

let cachedBankPromise: Promise<ModelTraceBank> | null = null;

export function loadModelTraceBank(): Promise<ModelTraceBank> {
  if (!cachedBankPromise) {
    cachedBankPromise = import("./unifiedBank.json").then(
      (mod) => ((mod as { default?: ModelTraceBank }).default ?? mod) as ModelTraceBank,
    );
  }
  return cachedBankPromise;
}

function parseModelTraceNumbers(text: string): number[] {
  const runs: number[][] = [];
  let current: number[] = [];
  let previousEnd = 0;
  for (const match of String(text).matchAll(/\d+/g)) {
    const separator = String(text).slice(previousEnd, match.index);
    const value = Number(match[0]);
    if (current.length > 0 && /\p{L}/u.test(separator)) {
      runs.push(current);
      current = [];
    }
    if (value >= VALUE_MIN && value <= VALUE_MAX) current.push(value);
    previousEnd = (match.index ?? 0) + match[0].length;
  }
  if (current.length > 0) runs.push(current);
  return runs.reduce((best, run) => (run.length > best.length ? run : best), [] as number[]);
}

function countNumbers(numbers: readonly number[]): number[] {
  const counts = Array<number>(DIMENSION).fill(0);
  for (const num of numbers) {
    counts[num - VALUE_MIN]! += 1;
  }
  return counts;
}

function mean(values: readonly number[]): number {
  return values.reduce((total, value) => total + value, 0) / values.length;
}

function standardize(values: readonly number[]): number[] {
  const center = mean(values);
  const variance = mean(values.map((v) => (v - center) ** 2));
  const scale = Math.max(Math.sqrt(variance), 1e-12);
  return values.map((v) => (v - center) / scale);
}

function dot(left: readonly number[], right: readonly number[]): number {
  let value = 0;
  for (let i = 0; i < left.length; i += 1) value += left[i]! * right[i]!;
  return value;
}

function normalized(values: readonly number[]): number[] {
  const scale = Math.max(Math.sqrt(dot(values, values)), 1e-12);
  return values.map((v) => v / scale);
}

function subtractBasis(
  values: readonly number[],
  basis: readonly (readonly number[])[] | undefined,
): number[] {
  const output = values.slice();
  for (const vector of basis ?? []) {
    const projection = dot(output, vector);
    for (let i = 0; i < output.length; i += 1) output[i]! -= projection * vector[i]!;
  }
  return output;
}

function hellingerFeature(counts: readonly number[]): number[] {
  const total = counts.reduce((sum, v) => sum + v, 0) + ALPHA * DIMENSION;
  return counts.map((v) => Math.sqrt((v + ALPHA) / total));
}

function splitIntoFour(values: readonly number[]): number[][] {
  const base = Math.floor(values.length / 4);
  const remainder = values.length % 4;
  const chunks: number[][] = [];
  let start = 0;
  for (let i = 0; i < 4; i += 1) {
    const size = base + (i < remainder ? 1 : 0);
    chunks.push(values.slice(start, start + size));
    start += size;
  }
  return chunks;
}

function orderedBlockFeature(numbers: readonly number[]): number[] {
  const pieces: number[] = [];
  for (const chunk of splitIntoFour(numbers)) {
    const bins = Array<number>(16).fill(0.5);
    for (const value of chunk) {
      const idx = Math.min(15, Math.floor(((value - 1) / 355) * 16));
      bins[idx]! += 1;
    }
    const total = bins.reduce((sum, v) => sum + v, 0);
    pieces.push(...bins.map((v) => Math.sqrt(v / total)));
  }
  const lastDigits = Array<number>(10).fill(0.5);
  for (const value of numbers) {
    lastDigits[value % 10]! += 1;
  }
  const lastTotal = lastDigits.reduce((sum, v) => sum + v, 0);
  pieces.push(...lastDigits.map((v) => Math.sqrt(v / lastTotal)));
  return pieces;
}

function robustScoreNumbers(numbers: readonly number[], bank: ModelTraceBank): number[] {
  const hell = bank.robust.hellinger;
  const feat = hellingerFeature(countNumbers(numbers));
  let projected = feat.map((v, i) => (v - hell.feature_mean[i]!) / hell.feature_scale[i]!);
  projected = normalized(subtractBasis(projected, hell.nuisance_basis));
  const marginal = standardize(hell.centroids.map((c) => dot(projected, c)));

  const ob = bank.robust.ordered_blocks;
  const weight = ob ? Number(ob.weight ?? 0) : 0;
  if (!ob || weight === 0) return marginal;

  const obFeat = orderedBlockFeature(numbers);
  const stdFeat = obFeat.map((v, i) => (v - ob.feature_mean[i]!) / ob.feature_scale[i]!);
  const unit = normalized(stdFeat);
  const envScores = ob.environment_centroids.map((cs) => cs.map((c) => dot(unit, c)));
  const template = standardize(
    ob.centroids.map((_, modelIdx) => Math.max(...envScores.map((s) => s[modelIdx]!))),
  );
  const obProj = normalized(subtractBasis(stdFeat, ob.nuisance_basis));
  const nuisance = standardize(ob.centroids.map((c) => dot(obProj, c)));
  const ordered = standardize(template.map((v, i) => 0.5 * v + 0.5 * nuisance[i]!));
  return marginal.map((v, i) => (1 - weight) * v + weight * ordered[i]!);
}

function softmax(values: readonly number[]): number[] {
  const maxVal = Math.max(...values);
  const weights = values.map((v) => Math.exp(v - maxVal));
  const total = weights.reduce((s, v) => s + v, 0);
  return weights.map((v) => v / total);
}

function jsSimilarity(left: readonly number[], right: readonly number[]): number {
  const leftTotal = left.reduce((s, v) => s + v, 0);
  const rightTotal = right.reduce((s, v) => s + v, 0) + ALPHA * DIMENSION;
  const p = left.map((v) => v / leftTotal);
  const q = right.map((v) => (v + ALPHA) / rightTotal);
  const mid = p.map((v, i) => (v + q[i]!) / 2);
  const div = (vals: readonly number[]) =>
    vals.reduce((t, v, i) => t + (v ? v * Math.log(v / mid[i]!) : 0), 0);
  return 1 - Math.sqrt((div(p) + div(q)) / (2 * Math.log(2)));
}

export function analyzeModelTraceOutputs(
  outputs: readonly { readonly text: string; readonly expectedCount?: number }[],
  bank: ModelTraceBank,
): ModelTraceReport {
  const modelIds = bank.models.map((m) => m.id);
  const valid: Array<{ counts: number[]; scores: number[] }> = [];
  const diagnostics: ModelTraceDiagnostic[] = [];

  outputs.forEach((item, index) => {
    const expected = Number(item.expectedCount ?? 0);
    const numbers = parseModelTraceNumbers(item.text || "");
    const minimum = expected > 0 ? Math.max(80, Math.ceil(expected * 0.55)) : 80;
    const accepted = numbers.length >= minimum;
    diagnostics.push({
      index,
      parsedNumbers: numbers.length,
      minimumNumbers: minimum,
      accepted,
    });
    if (accepted) {
      valid.push({
        counts: countNumbers(numbers),
        scores: robustScoreNumbers(numbers, bank),
      });
    }
  });

  if (valid.length === 0) {
    throw new Error(t("codex:degrade.modeltrace.insufficientNumbers"));
  }

  const combinedScores = modelIds.map((_, modelIdx) => mean(valid.map((v) => v.scores[modelIdx]!)));
  const calKey = String(Math.min(valid.length, 3));
  const beta = Number(bank.calibration[calKey]?.beta ?? 1);
  const probabilities = softmax(combinedScores.map((v) => beta * v));
  const pooledCounts = Array.from({ length: DIMENSION }, (_, idx) =>
    valid.reduce((sum, item) => sum + item.counts[idx]!, 0),
  );
  const modelMap = new Map(bank.models.map((m) => [m.id, m]));
  const familyOrder = [...new Set(bank.models.map((m) => m.family || "models"))];
  const familyNames = Object.fromEntries(
    familyOrder.map((fam) => [
      fam,
      bank.models.find((m) => (m.family || "models") === fam)?.family_name || fam,
    ]),
  );

  const prelim = modelIds
    .map((id, idx) => {
      const entry = modelMap.get(id)!;
      const fam = entry.family || "models";
      return {
        model: id,
        displayName: entry.display_name,
        probability: probabilities[idx]!,
        profileSimilarity: jsSimilarity(pooledCounts, entry.counts),
        score: combinedScores[idx]!,
        family: fam,
        familyName: familyNames[fam] ?? fam,
      };
    })
    .sort((a, b) => b.probability - a.probability);

  const famProbMap = Object.fromEntries(
    familyOrder.map((fam) => [
      fam,
      prelim.filter((r) => r.family === fam).reduce((s, r) => s + r.probability, 0),
    ]),
  );

  const results: ModelTraceCandidateResult[] = prelim.map((r) => ({
    ...r,
    conditionalProbability: famProbMap[r.family] ? r.probability / famProbMap[r.family]! : 0,
  }));

  const winningFamily = familyOrder.reduce((best, fam) =>
    (famProbMap[fam] ?? 0) > (famProbMap[best] ?? 0) ? fam : best,
  );

  return {
    prediction: results[0]!.model,
    predictionName: results[0]!.displayName,
    probability: results[0]!.probability,
    usedOutputs: valid.length,
    results,
    diagnostics,
    familyPrediction: winningFamily,
    familyPredictionName: familyNames[winningFamily] ?? winningFamily,
    familyProbability: famProbMap[winningFamily] ?? 0,
    familyProbabilities: familyOrder.map((fam) => ({
      family: fam,
      displayName: familyNames[fam] ?? fam,
      probability: famProbMap[fam] ?? 0,
    })),
  };
}
