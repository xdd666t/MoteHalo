#!/usr/bin/env node
/**
 * MoteHalo Web TypeScript Compiler AST 质量与循环依赖扫描器
 *
 * 使用 web/node_modules/typescript 真实 AST 精确扫描 web/packages 下的生产源码：
 *   1. React 组件本体长度（> maxComponentLines）
 *   2. 普通函数 / 自定义 Hook / 类方法长度（> maxFuncLines）
 *   3. 函数 / 组件控制流最大嵌套深度（> maxNesting；if/for/while/do/switch/try 计层，else if 不叠加）
 *   4. 类型逃逸拦截：`as unknown as` 计数、`as any` 位置、`@ts-ignore/@ts-nocheck/@ts-expect-error` 注释指令
 *   5. 文件级运行时循环依赖检测（Tarjan SCC + 最短环路重建，自动忽略纯 import/export type）
 *
 * 输出 JSON 到 stdout，供 `motehalo-cli arch check` 与 `arch audit` 消费。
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
const TS_SUPPRESS_RE = /@ts-(?:ignore|nocheck|expect-error)\b/g;
const I18N_CJK_RE = /[\p{Script=Han}，。！？；：（）【】、]/u;
const I18N_IGNORE_REASON_RE = /@i18n-ignore:\s*\S/;
const RESOLVE_EXTS = [".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"];

function parseArgs(argv) {
  let maxComponentLines = 400;
  let maxFuncLines = 150;
  let maxNesting = 4;
  let relRoot = repoRoot;
  let packagesRoot = path.join(webDir, "packages");
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--max-component-lines" && argv[i + 1]) {
      maxComponentLines = Number.parseInt(argv[++i], 10);
    } else if (arg === "--max-func-lines" && argv[i + 1]) {
      maxFuncLines = Number.parseInt(argv[++i], 10);
    } else if (arg === "--max-nesting" && argv[i + 1]) {
      maxNesting = Number.parseInt(argv[++i], 10);
    } else if (arg === "--repo-root" && argv[i + 1]) {
      relRoot = path.resolve(argv[++i]);
    } else if (arg === "--packages-root" && argv[i + 1]) {
      packagesRoot = path.resolve(argv[++i]);
    }
  }
  return { maxComponentLines, maxFuncLines, maxNesting, relRoot, packagesRoot };
}

function loadTypeScript() {
  const req = createRequire(path.join(webDir, "package.json"));
  return req("typescript");
}

function toPosix(p) {
  return p.replace(/\\/g, "/");
}

function isProdTSFile(name) {
  if (!(name.endsWith(".ts") || name.endsWith(".tsx")) || name.endsWith(".d.ts")) {
    return false;
  }
  return !(
    name.endsWith(".test.ts") ||
    name.endsWith(".test.tsx") ||
    name.endsWith(".spec.ts") ||
    name.endsWith(".spec.tsx")
  );
}

function collectSourceFiles(rootDir) {
  const files = [];
  if (!fs.existsSync(rootDir)) return files;
  const stack = [rootDir];
  while (stack.length > 0) {
    const dir = stack.pop();
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory()) {
        if (!IGNORED_DIRS.has(entry.name)) stack.push(path.join(dir, entry.name));
        continue;
      }
      if (entry.isFile() && isProdTSFile(entry.name)) {
        files.push(path.join(dir, entry.name));
      }
    }
  }
  files.sort();
  return files;
}

function buildWorkspaceEntryMap(packagesRoot, relRoot) {
  const entries = new Map();
  if (!fs.existsSync(packagesRoot)) return entries;
  const stack = [packagesRoot];
  while (stack.length > 0) {
    const dir = stack.pop();
    const pkgPath = path.join(dir, "package.json");
    if (fs.existsSync(pkgPath)) {
      try {
        const pkg = JSON.parse(fs.readFileSync(pkgPath, "utf8"));
        if (pkg.name) {
          for (const candidate of ["src/index.ts", "src/index.tsx", "index.ts", "index.tsx"]) {
            const abs = path.join(dir, candidate);
            if (fs.existsSync(abs)) {
              entries.set(pkg.name, toPosix(path.relative(relRoot, abs)));
              break;
            }
          }
        }
      } catch {
        // ignore invalid package.json
      }
    }
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory() && !IGNORED_DIRS.has(entry.name) && entry.name !== "src") {
        stack.push(path.join(dir, entry.name));
      }
    }
  }
  return entries;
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
      const calleeName = ts.isIdentifier(cur.expression)
        ? cur.expression.text
        : ts.isPropertyAccessExpression(cur.expression)
          ? cur.expression.name.text
          : "";
      if (HOC_CALLEES.has(calleeName)) {
        cur = cur.arguments[0];
        continue;
      }
    }
    break;
  }
  return cur && (ts.isArrowFunction(cur) || ts.isFunctionExpression(cur)) ? cur : null;
}

function isUpperComponentName(name) {
  return /^[A-Z][A-Za-z0-9_]*$/.test(name);
}

function nodeStartLine(sf, node) {
  return sf.getLineAndCharacterOfPosition(node.getStart(sf)).line + 1;
}

function nodeLineSpan(sf, node) {
  const start = sf.getLineAndCharacterOfPosition(node.getStart(sf)).line;
  const end = sf.getLineAndCharacterOfPosition(node.getEnd()).line;
  return end - start + 1;
}

function isAsUnknownAs(ts, node) {
  if (!ts.isAsExpression(node)) return false;
  let inner = node.expression;
  while (ts.isParenthesizedExpression(inner)) inner = inner.expression;
  return ts.isAsExpression(inner) && inner.type.kind === ts.SyntaxKind.UnknownKeyword;
}

function isAsAny(ts, node) {
  return ts.isAsExpression(node) && node.type.kind === ts.SyntaxKind.AnyKeyword;
}

function isTsLoopOrBranch(ts, node) {
  return (
    ts.isForStatement(node) ||
    ts.isForInStatement(node) ||
    ts.isForOfStatement(node) ||
    ts.isWhileStatement(node) ||
    ts.isDoStatement(node) ||
    ts.isSwitchStatement(node) ||
    ts.isTryStatement(node)
  );
}

function measureMaxNesting(ts, bodyNode) {
  let maxDepth = 0;

  function walk(node, depth) {
    if (!node) return;
    if (node !== bodyNode && ts.isFunctionDeclaration(node) && node.name) {
      return;
    }
    if (ts.isIfStatement(node)) {
      const next = depth + 1;
      if (next > maxDepth) maxDepth = next;
      walk(node.thenStatement, next);
      if (node.elseStatement) {
        walk(node.elseStatement, ts.isIfStatement(node.elseStatement) ? depth : next);
      }
      return;
    }
    if (isTsLoopOrBranch(ts, node)) {
      const next = depth + 1;
      if (next > maxDepth) maxDepth = next;
      ts.forEachChild(node, (child) => walk(child, next));
      return;
    }
    ts.forEachChild(node, (child) => walk(child, depth));
  }

  walk(bodyNode, 0);
  return maxDepth;
}

function isTypeOnlyImport(ts, node) {
  const clause = node.importClause;
  if (!clause) return false;
  if (clause.isTypeOnly) return true;
  if (clause.name) return false;
  const nb = clause.namedBindings;
  if (nb && ts.isNamedImports(nb) && nb.elements.length > 0) {
    return nb.elements.every((el) => el.isTypeOnly);
  }
  return false;
}

function isTypeOnlyExport(ts, node) {
  if (node.isTypeOnly) return true;
  const ec = node.exportClause;
  if (ec && ts.isNamedExports(ec) && ec.elements.length > 0) {
    return ec.elements.every((el) => el.isTypeOnly);
  }
  return false;
}

function resolveImportTarget(fromRel, spec, knownFiles, workspaceEntries) {
  if (!spec) return null;
  if (workspaceEntries.has(spec)) {
    const mapped = workspaceEntries.get(spec);
    return knownFiles.has(mapped) ? mapped : null;
  }
  if (!spec.startsWith(".")) return null;
  const cleanSpec = spec.split("?")[0];
  const base = toPosix(path.posix.normalize(path.posix.join(path.posix.dirname(fromRel), cleanSpec)));
  if (knownFiles.has(base)) return base;
  for (const ext of RESOLVE_EXTS) {
    if (knownFiles.has(base + ext)) return base + ext;
  }
  if (base.endsWith(".js")) {
    const stem = base.slice(0, -3);
    for (const ext of [".ts", ".tsx"]) {
      if (knownFiles.has(stem + ext)) return stem + ext;
    }
  }
  for (const ext of RESOLVE_EXTS) {
    if (knownFiles.has(`${base}/index${ext}`)) return `${base}/index${ext}`;
  }
  return null;
}

function computeSCCs(graph) {
  const nodes = Array.from(graph.keys()).sort();
  const indexMap = new Map();
  const lowlink = new Map();
  const onStack = new Set();
  const stack = [];
  const sccs = [];
  let nextIdx = 0;

  function strongConnect(node) {
    indexMap.set(node, nextIdx);
    lowlink.set(node, nextIdx);
    nextIdx += 1;
    stack.push(node);
    onStack.add(node);

    for (const edge of graph.get(node) ?? []) {
      const target = edge.target;
      if (!graph.has(target)) continue;
      if (!indexMap.has(target)) {
        strongConnect(target);
        lowlink.set(node, Math.min(lowlink.get(node), lowlink.get(target)));
      } else if (onStack.has(target)) {
        lowlink.set(node, Math.min(lowlink.get(node), indexMap.get(target)));
      }
    }

    if (lowlink.get(node) !== indexMap.get(node)) return;
    const comp = [];
    while (stack.length > 0) {
      const member = stack.pop();
      onStack.delete(member);
      comp.push(member);
      if (member === node) break;
    }
    sccs.push(comp.sort());
  }

  for (const node of nodes) {
    if (!indexMap.has(node)) strongConnect(node);
  }
  return sccs;
}

function findShortestCycle(graph, members) {
  const memberSet = new Set(members);
  const start = members[0];
  const queue = [{ node: start, path: [start], firstEdge: null }];
  const visited = new Set();

  while (queue.length > 0) {
    const { node, path: curPath, firstEdge } = queue.shift();
    const edges = (graph.get(node) ?? [])
      .filter((e) => memberSet.has(e.target))
      .sort((a, b) => a.target.localeCompare(b.target) || a.line - b.line);
    for (const edge of edges) {
      const meta = firstEdge ?? edge;
      if (edge.target === start) {
        return {
          entryFile: start,
          line: meta.line,
          specifier: meta.specifier,
          nodes: [...curPath, start],
        };
      }
      if (!visited.has(edge.target)) {
        visited.add(edge.target);
        queue.push({ node: edge.target, path: [...curPath, edge.target], firstEdge: meta });
      }
    }
  }
  return null;
}

function findCycles(graph) {
  const cycles = [];
  for (const members of computeSCCs(graph)) {
    if (members.length === 1) {
      const selfEdge = (graph.get(members[0]) ?? []).find((e) => e.target === members[0]);
      if (selfEdge) {
        cycles.push({
          entryFile: members[0],
          line: selfEdge.line,
          specifier: selfEdge.specifier,
          nodes: [members[0], members[0]],
        });
      }
      continue;
    }
    const found = findShortestCycle(graph, members);
    if (found) cycles.push(found);
  }
  cycles.sort((a, b) => a.entryFile.localeCompare(b.entryFile) || a.nodes.length - b.nodes.length);
  return cycles;
}

function scanCommentDirectives(ts, raw, sf, relFromRepo) {
  const hits = [];
  const scanner = ts.createScanner(ts.ScriptTarget.Latest, false, sf.languageVariant, raw);
  let token = scanner.scan();
  while (token !== ts.SyntaxKind.EndOfFileToken) {
    if (
      token === ts.SyntaxKind.SingleLineCommentTrivia ||
      token === ts.SyntaxKind.MultiLineCommentTrivia
    ) {
      const text = scanner.getTokenText();
      const basePos = scanner.getTokenPos();
      TS_SUPPRESS_RE.lastIndex = 0;
      let match;
      while ((match = TS_SUPPRESS_RE.exec(text)) !== null) {
        const line = sf.getLineAndCharacterOfPosition(basePos + match.index).line + 1;
        hits.push({ file: relFromRepo, line, directive: match[0] });
      }
    }
    token = scanner.scan();
  }
  return hits;
}

function recordMax(bucket, locations, key, val, line) {
  if (!bucket[key] || val > bucket[key]) {
    bucket[key] = val;
    locations[key] = line;
  }
}

function recordCallableMetrics(ctx, name, spanNode, bodyNode) {
  const span = nodeLineSpan(ctx.sf, spanNode);
  const line = nodeStartLine(ctx.sf, spanNode);
  const key = `${ctx.relFromRepo}::${name}`;
  const isComp = ctx.isTsx && isUpperComponentName(name);

  if (isComp && span > ctx.opts.maxComponentLines) {
    recordMax(ctx.out.components, ctx.out.locations, key, span, line);
  } else if (!isComp && span > ctx.opts.maxFuncLines) {
    recordMax(ctx.out.functions, ctx.out.locations, key, span, line);
  }

  if (!bodyNode) return;
  const depth = measureMaxNesting(ctx.ts, bodyNode);
  if (depth > ctx.opts.maxNesting) {
    recordMax(ctx.out.nesting, ctx.out.locations, key, depth, line);
  }
  if (depth >= 4) {
    ctx.out.nestingWatch.push({
      key,
      file: ctx.relFromRepo,
      name,
      line,
      lines: span,
      depth,
    });
  }
}

function inspectTopLevelDecls(ctx, node) {
  const { ts } = ctx;
  if (ts.isFunctionDeclaration(node) && node.body && node.name) {
    recordCallableMetrics(ctx, node.name.text, node, node.body);
    return;
  }
  if (ts.isVariableStatement(node)) {
    for (const decl of node.declarationList.declarations) {
      if (!ts.isIdentifier(decl.name) || !decl.initializer) continue;
      const fnNode = unwrapCallableInit(ts, decl.initializer);
      if (fnNode) recordCallableMetrics(ctx, decl.name.text, decl, fnNode.body);
    }
    return;
  }
  if (ts.isClassDeclaration(node) && node.name) {
    const className = node.name.text;
    for (const member of node.members) {
      if (ts.isMethodDeclaration(member) && member.body && ts.isIdentifier(member.name)) {
        recordCallableMetrics(ctx, `${className}.${member.name.text}`, member, member.body);
      }
    }
  }
}

function extractRuntimeImportSpec(ts, node) {
  if (ts.isImportDeclaration(node) && ts.isStringLiteral(node.moduleSpecifier)) {
    if (!isTypeOnlyImport(ts, node)) return node.moduleSpecifier.text;
  }
  if (ts.isExportDeclaration(node) && node.moduleSpecifier && ts.isStringLiteral(node.moduleSpecifier)) {
    if (!isTypeOnlyExport(ts, node)) return node.moduleSpecifier.text;
  }
  if (
    ts.isCallExpression(node) &&
    node.arguments.length === 1 &&
    ts.isStringLiteral(node.arguments[0])
  ) {
    const isDynImport = node.expression.kind === ts.SyntaxKind.ImportKeyword;
    const isRequire = ts.isIdentifier(node.expression) && node.expression.text === "require";
    if (isDynImport || isRequire) return node.arguments[0].text;
  }
  return null;
}

function truncateI18nPreview(s) {
  const clean = s.replace(/\s+/g, " ").trim();
  return clean.length <= 32 ? clean : clean.slice(0, 32) + "…";
}

function hasI18nIgnoreWithReason(lines, line1Based) {
  if (line1Based >= 1 && line1Based <= lines.length && I18N_IGNORE_REASON_RE.test(lines[line1Based - 1])) {
    return true;
  }
  if (line1Based >= 2 && I18N_IGNORE_REASON_RE.test(lines[line1Based - 2])) {
    return true;
  }
  return false;
}

function isI18nExemptFile(relFromRepo) {
  const posix = relFromRepo.replace(/\\/g, "/");
  return (
    posix.includes("/locales/") ||
    posix.includes("/src/generated/") ||
    posix.includes("/__tests__/") ||
    posix.endsWith(".d.ts")
  );
}

function extractI18nLiteralText(ts, node) {
  if (
    ts.isStringLiteral(node) ||
    ts.isNoSubstitutionTemplateLiteral(node) ||
    ts.isTemplateHead(node) ||
    ts.isTemplateMiddle(node) ||
    ts.isTemplateTail(node) ||
    ts.isJsxText(node)
  ) {
    return node.text || "";
  }
  return null;
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  const ts = loadTypeScript();
  const relRoot = opts.relRoot;
  const files = collectSourceFiles(opts.packagesRoot);
  const workspaceEntries = buildWorkspaceEntryMap(opts.packagesRoot, relRoot);

  const fileEntries = files.map((absFile) => ({
    absFile,
    relFromRepo: toPosix(path.relative(relRoot, absFile)),
  }));
  const knownFiles = new Set(fileEntries.map((f) => f.relFromRepo));
  const importGraph = new Map();
  for (const rel of knownFiles) importGraph.set(rel, []);

  const out = {
    components: Object.create(null),
    functions: Object.create(null),
    asUnknown: Object.create(null),
    asAny: Object.create(null),
    nesting: Object.create(null),
    locations: Object.create(null),
    tsSuppress: [],
    i18nHardcoded: [],
    cycles: [],
    nestingWatch: [],
  };

  for (const { absFile, relFromRepo } of fileEntries) {
    const raw = fs.readFileSync(absFile, "utf8");
    const rawLines = raw.replace(/\r\n/g, "\n").split("\n");
    const skipI18nScan = isI18nExemptFile(relFromRepo);
    const seenI18nLines = new Set();
    const isTsx = absFile.endsWith(".tsx");
    const sf = ts.createSourceFile(
      absFile,
      raw,
      ts.ScriptTarget.Latest,
      true,
      isTsx ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
    );

    out.tsSuppress.push(...scanCommentDirectives(ts, raw, sf, relFromRepo));

    let asUnknownCount = 0;
    let asUnknownFirstLine = 0;
    let asAnyCount = 0;
    let asAnyFirstLine = 0;
    const edges = importGraph.get(relFromRepo);
    const ctx = { ts, sf, relFromRepo, isTsx, opts, out };

    function visit(node, depth) {
      if (isAsUnknownAs(ts, node)) {
        asUnknownCount += 1;
        if (!asUnknownFirstLine) asUnknownFirstLine = nodeStartLine(sf, node);
      } else if (isAsAny(ts, node)) {
        asAnyCount += 1;
        if (!asAnyFirstLine) asAnyFirstLine = nodeStartLine(sf, node);
      }

      const spec = extractRuntimeImportSpec(ts, node);
      if (spec) {
        const target = resolveImportTarget(relFromRepo, spec, knownFiles, workspaceEntries);
        if (target) edges.push({ target, line: nodeStartLine(sf, node), specifier: spec });
      }

      if (!skipI18nScan) {
        const litText = extractI18nLiteralText(ts, node);
        if (litText && I18N_CJK_RE.test(litText)) {
          const ln = nodeStartLine(sf, node);
          if (!seenI18nLines.has(ln) && !hasI18nIgnoreWithReason(rawLines, ln)) {
            seenI18nLines.add(ln);
            out.i18nHardcoded.push({
              file: relFromRepo,
              line: ln,
              text: truncateI18nPreview(litText),
            });
          }
        }
      }

      if (depth === 0) inspectTopLevelDecls(ctx, node);

      const nextDepth = ts.isFunctionLike(node) || ts.isClassLike(node) ? depth + 1 : depth;
      ts.forEachChild(node, (child) => visit(child, nextDepth));
    }

    ts.forEachChild(sf, (child) => visit(child, 0));

    if (asUnknownCount > 0) {
      out.asUnknown[relFromRepo] = asUnknownCount;
      out.locations[`asUnknown::${relFromRepo}`] = asUnknownFirstLine;
    }
    if (asAnyCount > 0) {
      out.asAny[relFromRepo] = asAnyCount;
      out.locations[`asAny::${relFromRepo}`] = asAnyFirstLine;
    }
  }

  out.cycles = findCycles(importGraph);
  out.nestingWatch.sort((a, b) => b.depth - a.depth || b.lines - a.lines);
  out.nestingWatch = out.nestingWatch.slice(0, 30);

  process.stdout.write(JSON.stringify(out) + "\n");
}

main();
