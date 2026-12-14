import type { DegradeJsonValue } from "./benchmarks";

// 严格线性扫描 JSON 解析器，拒绝重复键与精度丢失数字。
export function parseExactJson(text: string): DegradeJsonValue {
  let offset = 0;
  const whitespace = () => {
    while (/[\t\n\r ]/.test(text[offset] ?? "") && offset < text.length) offset++;
  };
  const fail = (): never => {
    throw new Error("Invalid exact JSON");
  };
  const readString = (): string => {
    if (text[offset++] !== '"') return fail();
    const start = offset - 1;
    while (offset < text.length) {
      const char = text[offset++];
      if (char === "\\") offset++;
      else if (char === '"') return JSON.parse(text.slice(start, offset)) as string;
    }
    return fail();
  };
  const decimal = (token: string): string => {
    const [coefficient, exponent = "0"] = token.toLowerCase().split("e");
    const [whole, fraction = ""] = coefficient.replace(/^-/, "").split(".");
    let digits = (whole + fraction).replace(/^0+/, "");
    if (!digits) return "0";
    let end = digits.length;
    while (digits[end - 1] === "0") end--;
    const power = Number(exponent) - fraction.length + digits.length - end;
    digits = digits.slice(0, end);
    return `${coefficient.startsWith("-") ? "-" : ""}${digits}e${power}`;
  };
  const readValue = (depth: number): DegradeJsonValue => {
    if (depth > 64) return fail();
    whitespace();
    const char = text[offset];
    if (char === '"') return readString();
    if (char === "{" || char === "[") {
      const isObj = char === "{";
      const result: Record<string, DegradeJsonValue> = Object.create(null);
      const items: DegradeJsonValue[] = [];
      const keys = new Set<string>();
      const close = isObj ? "}" : "]";
      offset++;
      whitespace();
      if (text[offset] === close) {
        offset++;
        return isObj ? result : items;
      }
      while (offset < text.length) {
        whitespace();
        let key = "";
        if (isObj) {
          key = readString();
          if (keys.has(key)) return fail();
          keys.add(key);
          whitespace();
          if (text[offset++] !== ":") return fail();
        }
        const item = readValue(depth + 1);
        if (isObj) result[key] = item;
        else items.push(item);
        whitespace();
        const delimiter = text[offset++];
        if (delimiter === close) return isObj ? result : items;
        if (delimiter !== ",") return fail();
      }
      return fail();
    }
    for (const literal of ["true", "false", "null"]) {
      if (text.startsWith(literal, offset)) {
        offset += literal.length;
        return JSON.parse(literal) as DegradeJsonValue;
      }
    }
    const num = /^-?(?:0|[1-9]\d*)(?:\.\d+)?(?:[eE][+-]?\d+)?/.exec(text.slice(offset))?.[0];
    if (!num) return fail();
    offset += num.length;
    const parsed = Number(num);
    if (!Number.isFinite(parsed) || decimal(num) !== decimal(String(parsed))) return fail();
    return parsed;
  };
  const res = readValue(0);
  whitespace();
  if (offset !== text.length) return fail();
  return res;
}

export function exactJsonEqual(
  actual: DegradeJsonValue | undefined,
  expected: DegradeJsonValue,
): boolean {
  if (actual === expected) return true;
  if (
    actual === null ||
    expected === null ||
    typeof actual !== "object" ||
    typeof expected !== "object"
  ) {
    return false;
  }
  if (Array.isArray(actual) !== Array.isArray(expected)) return false;
  const keys = Object.keys(expected);
  return (
    Object.keys(actual).length === keys.length &&
    keys.every(
      (key) =>
        Object.prototype.hasOwnProperty.call(actual, key) &&
        exactJsonEqual(
          (actual as Record<string, DegradeJsonValue>)[key],
          (expected as Record<string, DegradeJsonValue>)[key],
        ),
    )
  );
}
