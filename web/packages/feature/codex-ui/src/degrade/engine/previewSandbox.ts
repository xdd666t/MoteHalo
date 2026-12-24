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

export interface DegradeSandboxOptions {
  readonly fitToViewport?: boolean;
}

const SANDBOX_FIT_SCRIPT = `(() => {
  const MIN_SCALE = 0.2;
  const FIT_PROPS = ['width', 'height', 'overflow', 'transform-origin', 'transform'];
  let rafId = 0;
  let origStyles = null;

  const snapshotStyles = (docEl) => {
    const saved = {};
    for (const prop of FIT_PROPS) {
      saved[prop] = [docEl.style.getPropertyValue(prop), docEl.style.getPropertyPriority(prop)];
    }
    return saved;
  };

  const restoreStyles = (docEl, saved) => {
    if (!saved) return;
    for (const prop of FIT_PROPS) {
      const [val, prio] = saved[prop];
      if (val) {
        docEl.style.setProperty(prop, val, prio);
      } else {
        docEl.style.removeProperty(prop);
      }
    }
  };

  const measureNaturalSize = (docEl, body) => {
    const bodyRect = body.getBoundingClientRect();
    const bs = getComputedStyle(body);
    const marginX = (parseFloat(bs.marginLeft) || 0) + (parseFloat(bs.marginRight) || 0);
    const marginY = (parseFloat(bs.marginTop) || 0) + (parseFloat(bs.marginBottom) || 0);
    const rawW = Math.max(docEl.scrollWidth, body.scrollWidth + marginX, Math.ceil(bodyRect.width) + marginX);
    const rawH = Math.max(docEl.scrollHeight, body.scrollHeight + marginY, Math.ceil(bodyRect.height) + marginY);
    return { rawW, rawH };
  };

  const applyFit = () => {
    rafId = 0;
    const docEl = document.documentElement;
    const body = document.body;
    if (!docEl || !body) return;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    if (vw <= 0 || vh <= 0) return;

    if (origStyles) {
      restoreStyles(docEl, origStyles);
    } else {
      origStyles = snapshotStyles(docEl);
    }

    docEl.style.setProperty('overflow', 'hidden', 'important');
    const { rawW, rawH } = measureNaturalSize(docEl, body);
    if (rawW <= vw - 2 && rawH <= vh - 2) {
      restoreStyles(docEl, origStyles);
      return;
    }

    const scale = Math.max(MIN_SCALE, Math.min(1, ((vw - 4) / rawW) * 0.96, ((vh - 4) / rawH) * 0.96));
    const tx = Math.max(0, (vw - rawW * scale) / 2);
    const ty = Math.max(0, (vh - rawH * scale) / 2);

    docEl.style.setProperty('width', rawW + 'px', 'important');
    docEl.style.setProperty('height', rawH + 'px', 'important');
    docEl.style.setProperty('transform-origin', '0 0', 'important');
    docEl.style.setProperty(
      'transform',
      'translate(' + tx.toFixed(2) + 'px, ' + ty.toFixed(2) + 'px) scale(' + scale.toFixed(5) + ')',
      'important',
    );
  };

  const scheduleFit = () => {
    if (rafId) cancelAnimationFrame(rafId);
    rafId = requestAnimationFrame(applyFit);
  };

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', scheduleFit, { once: true });
  } else {
    scheduleFit();
  }
  window.addEventListener('load', () => {
    scheduleFit();
    setTimeout(scheduleFit, 120);
  }, { once: true });
  window.addEventListener('resize', scheduleFit);
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(scheduleFit).catch(() => {});
  }
})();`;

const DOCTYPE_PREFIX_RE = /^(\uFEFF?\s*<!doctype\b[^>]*>)/i;
const HEAD_OPEN_RE = /<head\b[^>]*>/i;
const HTML_OPEN_RE = /<html\b[^>]*>/i;

function findTopLevelTagEnd(source: string, tagRe: RegExp): number {
  const match = tagRe.exec(source);
  if (!match || match.index === undefined) return -1;
  const before = source.slice(0, match.index);
  if (/<(script|style|body)\b/i.test(before)) return -1;
  const lastOpenComment = before.lastIndexOf("<!--");
  if (lastOpenComment >= 0 && before.indexOf("-->", lastOpenComment) < 0) return -1;
  return match.index + match[0].length;
}

export function buildDegradeSandboxDocument(html: string, options?: DegradeSandboxOptions): string {
  const fitScript = options?.fitToViewport ? `<script>${SANDBOX_FIT_SCRIPT}</script>` : "";
  const injection = `<meta http-equiv="Content-Security-Policy" content="${SANDBOX_CSP}"><meta name="referrer" content="no-referrer"><script>${SANDBOX_LOCKDOWN}</script>${fitScript}`;
  // 严格保持 <!doctype ...> 位于文档最首部，防止浏览器退回 Quirks Mode 破坏 100vh/flex 居中布局
  const doctypeMatch = html.match(DOCTYPE_PREFIX_RE);
  const doctypePrefix = doctypeMatch ? doctypeMatch[1]! : "";
  const rest = doctypePrefix ? html.slice(doctypePrefix.length) : html;

  const headEnd = findTopLevelTagEnd(rest, HEAD_OPEN_RE);
  if (headEnd >= 0) {
    return `${doctypePrefix}${rest.slice(0, headEnd)}${injection}${rest.slice(headEnd)}`;
  }

  const htmlEnd = findTopLevelTagEnd(rest, HTML_OPEN_RE);
  if (htmlEnd >= 0) {
    return `${doctypePrefix}${rest.slice(0, htmlEnd)}${injection}${rest.slice(htmlEnd)}`;
  }

  return `${doctypePrefix}${injection}${rest}`;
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
