// 严格不透明源沙盒隔离：只用于 <iframe sandbox="allow-scripts" srcDoc={...}>（绝不添加 allow-same-origin），
// 在生成 HTML 的脚本执行前注入严格 CSP 与全局高危接口禁用锁。
const SANDBOX_CSP =
  "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; connect-src 'none'; frame-src 'none'; child-src 'none'; worker-src 'none'; object-src 'none'; base-uri 'none'; form-action 'none'";

const SANDBOX_LOCKDOWN = `(() => {
  for (const key of ['RTCPeerConnection', 'webkitRTCPeerConnection', 'mozRTCPeerConnection', 'RTCDataChannel', 'WebTransport']) {
    try { Object.defineProperty(globalThis, key, { value: undefined, writable: false, configurable: false }); } catch (_) {}
  }
  for (const key of ['alert', 'confirm', 'prompt', 'print']) {
    try { Object.defineProperty(globalThis, key, { value: () => undefined, writable: false, configurable: false }); } catch (_) {}
  }
})()`;

export function buildDegradeSandboxDocument(html: string): string {
  return `<meta http-equiv="Content-Security-Policy" content="${SANDBOX_CSP}"><meta name="referrer" content="no-referrer"><script>${SANDBOX_LOCKDOWN}</script>${html}`;
}

export function downloadDegradeHtmlFile(filename: string, html: string): void {
  const blob = new Blob([html], { type: "text/html;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
