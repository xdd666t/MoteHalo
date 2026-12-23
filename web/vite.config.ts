import fs from "node:fs";
import path from "node:path";
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const rootDir = __dirname;

/**
 * 动态扫描 web/packages 下全部 @motehalo/* 工作区包，自动建立源码别名。
 * 新增独立平台包时无需手工修改 vite.config.ts。
 */
function discoverWorkspaceAliases(): Record<string, string> {
  const aliases: Record<string, string> = {};
  const packagesRoot = path.resolve(rootDir, "packages");
  const walk = (dir: string, depth: number) => {
    if (depth > 3 || !fs.existsSync(dir)) return;
    const pkgPath = path.join(dir, "package.json");
    const entryPath = path.join(dir, "src", "index.ts");
    if (fs.existsSync(pkgPath) && fs.existsSync(entryPath)) {
      try {
        const pkg = JSON.parse(fs.readFileSync(pkgPath, "utf8")) as { name?: string };
        if (pkg.name && pkg.name.startsWith("@motehalo/")) {
          aliases[pkg.name] = entryPath;
        }
      } catch {
        // ignore malformed package.json
      }
      return;
    }
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (!entry.isDirectory() || entry.name.startsWith(".") || entry.name === "node_modules") {
        continue;
      }
      walk(path.join(dir, entry.name), depth + 1);
    }
  };
  walk(packagesRoot, 0);
  return aliases;
}

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: discoverWorkspaceAliases(),
  },
  build: {
    reportCompressedSize: false,
    rollupOptions: {
      output: {
        manualChunks(id) {
          if (id.includes("node_modules/pinyin-pro")) return "vendor-pinyin";
          if (id.includes("node_modules/react") || id.includes("node_modules/scheduler")) return "vendor-react";
          if (id.includes("node_modules/lucide-react") || id.includes("node_modules/@dnd-kit")) return "vendor-ui";
          return undefined;
        },
      },
    },
  },
  server: {
    port: 5180,
    strictPort: true,
    proxy: {
      "/api": {
        target: "http://127.0.0.1:18180",
        changeOrigin: true,
      },
    },
  },
  test: {
    environment: "happy-dom",
    pool: "vmThreads",
    globals: true,
    include: ["packages/**/__tests__/**/*.test.{ts,tsx}"],
    testTimeout: 20000,
  },
});
