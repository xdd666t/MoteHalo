package persistence

import "strings"

// BuildOfflineDecryptorHTML 生成零 CDN、双击 file:// 即可脱机运行的单文件 AES-256-GCM 备份解密器。
func BuildOfflineDecryptorHTML(embeddedEnvelopeJSON string) string {
	safeJSON := strings.ReplaceAll(embeddedEnvelopeJSON, "</script>", `<\/script>`)
	return `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="UTF-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>MoteHalo 离线备份解密器</title>
<style>
  :root { color-scheme: light dark; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; }
  body { margin: 0; padding: 32px 16px; background: #F7F8FC; color: #181C26; }
  @media (prefers-color-scheme: dark) {
    body { background: #0E121B; color: #F1F5F9; }
    .card { background: #171D29 !important; border-color: #273042 !important; }
    input, textarea { background: #0E121B !important; color: #F1F5F9 !important; border-color: #273042 !important; }
  }
  .card { max-width: 720px; margin: 0 auto; background: #FFFFFF; border: 1px solid #E9ECF3; border-radius: 12px; padding: 24px; }
  h1 { margin: 0 0 8px; font-size: 20px; }
  p { margin: 0 0 16px; font-size: 13px; opacity: 0.78; line-height: 1.5; }
  .row { display: flex; gap: 8px; margin-bottom: 12px; }
  input { flex: 1; height: 38px; padding: 0 12px; border-radius: 8px; border: 1px solid #CBD5E1; font-size: 14px; }
  button { height: 38px; padding: 0 16px; border: 0; border-radius: 8px; background: #2563EB; color: #fff; font-weight: 600; cursor: pointer; }
  textarea { width: 100%; min-height: 320px; box-sizing: border-box; padding: 12px; border-radius: 8px; border: 1px solid #CBD5E1; font-family: ui-monospace, monospace; font-size: 12px; }
  .err { color: #DC2626; font-size: 13px; margin-bottom: 10px; }
</style>
</head>
<body>
<div class="card">
  <h1>MoteHalo 离线加密备份解密器</h1>
  <p>本文件 100% 离线运行（基于浏览器原生 WebCrypto PBKDF2-SHA256 + AES-256-GCM），不发起任何网络请求。输入导出或同步时设置的主密码即可恢复完整明文 JSON。</p>
  <div class="row">
    <input id="pwd" type="password" placeholder="请输入加密备份或同步时设置的主密码" />
    <button id="btn">立即解密</button>
  </div>
  <div id="err" class="err"></div>
  <textarea id="out" readonly placeholder="解密后的明文配置将显示在这里..."></textarea>
</div>
<script id="motehalo-payload" type="application/json">` + safeJSON + `</script>
<script>
const b64 = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
const gunzip = async (buf) => {
  if (typeof DecompressionStream !== "function") {
    throw new Error("当前浏览器不支持原生 gzip 解压，请使用新版 Chrome / Edge / Firefox / Safari");
  }
  const stream = new Blob([buf]).stream().pipeThrough(new DecompressionStream("gzip"));
  return new Uint8Array(await new Response(stream).arrayBuffer());
};
document.getElementById("btn").addEventListener("click", async () => {
  const errEl = document.getElementById("err");
  const outEl = document.getElementById("out");
  errEl.textContent = "";
  try {
    const pwd = document.getElementById("pwd").value;
    if (!pwd) throw new Error("请输入主密码");
    const env = JSON.parse(document.getElementById("motehalo-payload").textContent);
    const enc = new TextEncoder();
    const keyMat = await crypto.subtle.importKey("raw", enc.encode(pwd), "PBKDF2", false, ["deriveKey"]);
    const key = await crypto.subtle.deriveKey(
      { name: "PBKDF2", salt: b64(env.salt), iterations: env.iterations || 210000, hash: "SHA-256" },
      keyMat,
      { name: "AES-GCM", length: 256 },
      false,
      ["decrypt"]
    );
    let plain = await crypto.subtle.decrypt({ name: "AES-GCM", iv: b64(env.nonce) }, key, b64(env.ciphertext));
    if (env.compression === "gzip") {
      plain = await gunzip(plain);
    }
    const text = new TextDecoder().decode(plain);
    try {
      outEl.value = JSON.stringify(JSON.parse(text), null, 2);
    } catch (_) {
      outEl.value = text;
    }
  } catch (e) {
    errEl.textContent = "解密失败：" + (e && e.message ? e.message : "密码错误或密文损坏");
  }
});
</script>
</body>
</html>`
}
