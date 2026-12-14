#!/usr/bin/env node
/**
 * Mote Web TypeScript Compiler AST 质量指标扫描器
 *
 * 使用 web/node_modules/typescript 真实 AST 精确扫描 web/packages 下的生产源码：
 *   1. React 组件本体长度（> maxComponentLines）
 *   2. 普通函数 / 自定义 Hook / 类方法长度（> maxFuncLines）
 *   3. `as unknown as` 双重类型断言计数（忽略注释与字符串）
 *
 * 输出 JSON 到 stdout，供 `mote-cli arch check` / `arch tighten-ratchet` 消费。
 */

import fs from "node:fs";
import { createRequire } from "node:module";
import path from "node:path";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const webDir = path.resolve(__dirname, "..");
const repoRoot = path.resolve(webDir, "..");

const IGNORED_DIRS = new Set([
  "node_modules",
  "dist",
  ".tsbuild",
  "coverage",
  "__tests__",
  "generated",
]);

const HOC_CALLEES = new Set(["memo", "forwardRef", "observer", "lazy"]);

function parseArgs(argv) {
  let maxComponentLines = 400;
  let maxFuncLines = 150;
  let packagesRoot = path.join(webDir, "packages");
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--max-component-lines" && argv[i + 1]) {
      maxComponentLines = Number.parseInt(argv[++i], 10);
    } else if (arg === "--max-func-lines" && argv[i + 1]) {
      maxFuncLines = Number.parseInt(argv[++i], 10);
    } else if (arg === "--packages-root" && argv[i + 1]) {
      packagesRoot = path.resolve(argv[++i]);
    }
  }
  return { maxComponentLines, maxFuncLines, packagesRoot };
}

function loadTypeScript() {
  const req = createRequire(path.join(webDir, "package.json"));
  return req("typescript");
}

function toPosix(p) {
  return p.replace(/\\/g, "/");
}

function collectSourceFiles(rootDir) {
  const files = [];
  if (!fs.existsSync(rootDir)) return files;
  const stack = [rootDir];
  while (stack.length > 0) {
    const dir = stack.pop();
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory()) {
        if (!IGNORED_DIRS.has(entry.name)) {
          stack.push(path.join(dir, entry.name));
        }
        continue;
      }
      if (!entry.isFile()) continue;
      const name = entry.name;
      if (!(name.endsWith(".ts") || name.endsWith(".tsx")) || name.endsWith(".d.ts")) {
        continue;
      }
      if (
        name.endsWith(".test.ts") ||
        name.endsWith(".test.tsx") ||
        name.endsWith(".spec.ts") ||
        name.endsWith(".spec.tsx")
      ) {
        continue;
      }
      files.push(path.join(dir, name));
    }
  }
  files.sort();
  return files;
}

function unwrapCallableInit(ts, expr) {
  let cur = expr;
  while (cur) {
    if (ts.isParenthesizedExpression(cur)) {
      cur = cur.expression;
      continue;
    }
    if (ts.isAsExpression(cur) || ts.isSatisfiesExpression?.(cur)) {
      cur = cur.expression;
      continue;
    }
    if (ts.isCallExpression(cur) && cur.arguments.length > 0) {
      let calleeName = "";
      if (ts.isIdentifier(cur.expression)) {
        calleeName = cur.expression.text;
      } else if (ts.isPropertyAccessExpression(cur.expression)) {
        calleeName = cur.expression.name.text;
      }
      if (HOC_CALLEES.has(calleeName)) {
        cur = cur.arguments[0];
        continue;
      }
    }
    break;
  }
  if (cur && (ts.isArrowFunction(cur) || ts.isFunctionExpression(cur))) {
    return cur;
  }
  return null;
}

function isUpperComponentName(name) {
  return /^[A-Z][A-Za-z0-9_]*$/.test(name);
}

function nodeLineSpan(sf, node) {
  const start = sf.getLineAndCharacterOfPosition(node.getStart(sf)).line;
  const end = sf.getLineAndCharacterOfPosition(node.getEnd()).line;
  return end - start + 1;
}

function isAsUnknownAs(ts, node) {
  if (!ts.isAsExpression(node)) return false;
  let inner = node.expression;
  while (ts.isParenthesizedExpression(inner)) {
    inner = inner.expression;
  }
  return (
    ts.isAsExpression(inner) &&
    inner.type.kind === ts.SyntaxKind.UnknownKeyword
  );
}

function main() {
  const { maxComponentLines, maxFuncLines, packagesRoot } = parseArgs(process.argv.slice(2));
  const ts = loadTypeScript();
  const files = collectSourceFiles(packagesRoot);

  const components = Object.create(null);
  const functions = Object.create(null);
  const asUnknown = Object.create(null);

  const recordMax = (bucket, key, val) => {
    if (!bucket[key] || val > bucket[key]) {
      bucket[key] = val;
    }
  };

  for (const absFile of files) {
    const raw = fs.readFileSync(absFile, "utf8");
    const relFromRepo = toPosix(path.relative(repoRoot, absFile));
    const isTsx = absFile.endsWith(".tsx");
    const sf = ts.createSourceFile(
      absFile,
      raw,
      ts.ScriptTarget.Latest,
      true,
      isTsx ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
    );

    let asUnknownCount = 0;

    function visit(node, depth) {
      if (isAsUnknownAs(ts, node)) {
        asUnknownCount += 1;
      }

      // 仅检查顶层函数/组件与类方法，避免把组件内部嵌套的 memo/callback 重复当顶层函数计算
      if (depth === 0) {
        if (ts.isFunctionDeclaration(node) && node.body && node.name) {
          const name = node.name.text;
          const span = nodeLineSpan(sf, node);
          if (isTsx && isUpperComponentName(name)) {
            if (span > maxComponentLines) {
              recordMax(components, `${relFromRepo}::${name}`, span);
            }
          } else if (span > maxFuncLines) {
            recordMax(functions, `${relFromRepo}::${name}`, span);
          }
        } else if (ts.isVariableStatement(node)) {
          for (const decl of node.declarationList.declarations) {
            if (!ts.isIdentifier(decl.name) || !decl.initializer) continue;
            const fnNode = unwrapCallableInit(ts, decl.initializer);
            if (!fnNode) continue;
            const name = decl.name.text;
            const span = nodeLineSpan(sf, decl);
            if (isTsx && isUpperComponentName(name)) {
              if (span > maxComponentLines) {
                recordMax(components, `${relFromRepo}::${name}`, span);
              }
            } else if (span > maxFuncLines) {
              recordMax(functions, `${relFromRepo}::${name}`, span);
            }
          }
        } else if (ts.isClassDeclaration(node) && node.name) {
          const className = node.name.text;
          for (const member of node.members) {
            if (ts.isMethodDeclaration(member) && member.body && ts.isIdentifier(member.name)) {
              const span = nodeLineSpan(sf, member);
              if (span > maxFuncLines) {
                recordMax(functions, `${relFromRepo}::${className}.${member.name.text}`, span);
              }
            }
          }
        }
      }

      const nextDepth =
        ts.isFunctionLike(node) || ts.isClassLike(node) ? depth + 1 : depth;
      ts.forEachChild(node, (child) => visit(child, nextDepth));
    }

    ts.forEachChild(sf, (child) => visit(child, 0));

    if (asUnknownCount > 0) {
      asUnknown[relFromRepo] = asUnknownCount;
    }
  }

  process.stdout.write(
    JSON.stringify({ components, functions, asUnknown }) + "\n",
  );
}

main();
