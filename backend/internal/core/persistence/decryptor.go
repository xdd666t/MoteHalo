package persistence

import (
	"strings"

	"motehalo/backend/internal/core/i18n"
)

// BuildOfflineDecryptorHTML 生成零 CDN、双击 file:// 即可脱机运行的单文件 AES-256-GCM 备份解密器（内嵌中英双语切换，默认继承导出时刻语言）。
func BuildOfflineDecryptorHTML(embeddedEnvelopeJSON string) string {
	safeJSON := strings.ReplaceAll(embeddedEnvelopeJSON, "</script>", `<\/script>`)
	initialLang := string(i18n.CurrentLocale())
	if initialLang != string(i18n.LocaleEnUS) {
		initialLang = string(i18n.LocaleZhCN)
	}
	out := strings.ReplaceAll(offlineDecryptorHTMLTemplate, "__INITIAL_LANG__", initialLang)
	return strings.ReplaceAll(out, "__SAFE_JSON__", safeJSON)
}

// @i18n-ignore: embedded offline decryptor bilingual JS dictionary
const offlineDecryptorHTMLTemplate = `<!DOCTYPE html>
<html lang="__INITIAL_LANG__">
<head>
<meta charset="UTF-8" />
<meta name="viewport" content="width=device-width,initial-scale=1" />
<title>MoteHalo Offline Backup Decryptor</title>
<style>
  :root { color-scheme: light dark; font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; }
  body { margin: 0; padding: 32px 16px; background: #F7F8FC; color: #181C26; }
  @media (prefers-color-scheme: dark) {
    body { background: #0E121B; color: #F1F5F9; }
    .card { background: #171D29 !important; border-color: #273042 !important; }
    input, textarea, .lang-btn { background: #0E121B !important; color: #F1F5F9 !important; border-color: #273042 !important; }
  }
  .card { max-width: 720px; margin: 0 auto; background: #FFFFFF; border: 1px solid #E9ECF3; border-radius: 12px; padding: 24px; }
  .head { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 8px; }
  h1 { margin: 0; font-size: 20px; }
  .lang-btn { height: 30px; padding: 0 10px; border: 1px solid #CBD5E1; border-radius: 7px; background: #F8FAFC; color: #334155; font-size: 12px; font-weight: 600; cursor: pointer; }
  p { margin: 0 0 16px; font-size: 13px; opacity: 0.78; line-height: 1.5; }
  .row { display: flex; gap: 8px; margin-bottom: 12px; }
  input { flex: 1; height: 38px; padding: 0 12px; border-radius: 8px; border: 1px solid #CBD5E1; font-size: 14px; }
  .primary-btn { height: 38px; padding: 0 16px; border: 0; border-radius: 8px; background: #2563EB; color: #fff; font-weight: 600; cursor: pointer; }
  textarea { width: 100%; min-height: 320px; box-sizing: border-box; padding: 12px; border-radius: 8px; border: 1px solid #CBD5E1; font-family: ui-monospace, monospace; font-size: 12px; }
  .err { color: #DC2626; font-size: 13px; margin-bottom: 10px; }
</style>
</head>
<body>
<div class="card">
  <div class="head">
    <h1 id="title"></h1>
    <button id="langToggle" class="lang-btn" type="button"></button>
  </div>
  <p id="desc"></p>
  <div class="row">
    <input id="pwd" type="password" />
    <button id="btn" class="primary-btn" type="button"></button>
  </div>
  <div id="err" class="err"></div>
  <textarea id="out" readonly></textarea>
</div>
<script id="motehalo-payload" type="application/json">__SAFE_JSON__</script>
<script>
const COPY = {
  "zh-CN": {
    docTitle: "MoteHalo 离线备份解密器",
    title: "MoteHalo 离线加密备份解密器",
    desc: "本文件 100% 离线运行（基于浏览器原生 WebCrypto PBKDF2-SHA256 + AES-256-GCM），不发起任何网络请求。输入导出或同步时设置的主密码即可恢复完整明文 JSON。",
    pwdPlaceholder: "请输入加密备份或同步时设置的主密码",
    btn: "立即解密",
    outPlaceholder: "解密后的明文配置将显示在这里...",
    toggle: "EN",
    noGzip: "当前浏览器不支持原生 gzip 解压，请使用新版 Chrome / Edge / Firefox / Safari",
    needPwd: "请输入主密码",
    errPrefix: "解密失败：",
    errDefault: "密码错误或密文损坏"
  },
  "en-US": {
    docTitle: "MoteHalo Offline Backup Decryptor",
    title: "MoteHalo Offline Encrypted Backup Decryptor",
    desc: "This file runs 100% offline using your browser's WebCrypto (PBKDF2-SHA256 + AES-256-GCM) with zero network requests. Enter the passphrase used during export or sync to recover the plaintext JSON.",
    pwdPlaceholder: "Enter the backup or sync passphrase",
    btn: "Decrypt",
    outPlaceholder: "Decrypted plaintext configuration will appear here...",
    toggle: "中文",
    noGzip: "This browser does not support native gzip decompression. Use a modern Chrome / Edge / Firefox / Safari.",
    needPwd: "Please enter the passphrase",
    errPrefix: "Decryption failed: ",
    errDefault: "Wrong passphrase or corrupted ciphertext"
  }
};
let lang = "__INITIAL_LANG__";
const applyCopy = () => {
  const c = COPY[lang] || COPY["zh-CN"];
  document.documentElement.lang = lang;
  document.title = c.docTitle;
  document.getElementById("title").textContent = c.title;
  document.getElementById("desc").textContent = c.desc;
  document.getElementById("pwd").placeholder = c.pwdPlaceholder;
  document.getElementById("btn").textContent = c.btn;
  document.getElementById("out").placeholder = c.outPlaceholder;
  document.getElementById("langToggle").textContent = c.toggle;
};
applyCopy();
document.getElementById("langToggle").addEventListener("click", () => {
  lang = lang === "zh-CN" ? "en-US" : "zh-CN";
  applyCopy();
});
const b64 = (s) => Uint8Array.from(atob(s), (c) => c.charCodeAt(0));
const gunzip = async (buf) => {
  const c = COPY[lang] || COPY["zh-CN"];
  if (typeof DecompressionStream !== "function") {
    throw new Error(c.noGzip);
  }
  const stream = new Blob([buf]).stream().pipeThrough(new DecompressionStream("gzip"));
  return new Uint8Array(await new Response(stream).arrayBuffer());
};
document.getElementById("btn").addEventListener("click", async () => {
  const c = COPY[lang] || COPY["zh-CN"];
  const errEl = document.getElementById("err");
  const outEl = document.getElementById("out");
  errEl.textContent = "";
  try {
    const pwd = document.getElementById("pwd").value;
    if (!pwd) throw new Error(c.needPwd);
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
    errEl.textContent = c.errPrefix + (e && e.message ? e.message : c.errDefault);
  }
});
</script>
</body>
</html>`
