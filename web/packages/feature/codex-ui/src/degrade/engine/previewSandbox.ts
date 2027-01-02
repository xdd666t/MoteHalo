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

export const DEGRADE_PREVIEW_CONTROL_MSG = "motehalo-degrade-preview-control";
export const DEGRADE_PREVIEW_SETTLED_MSG = "motehalo-degrade-preview-settled";

export interface DegradeSandboxOptions {
  readonly fitToViewport?: boolean;
  readonly thumbnailMode?: boolean;
}

const SANDBOX_FIT_SCRIPT = `(() => {
  const MIN_SCALE = 0.2;
  const RESIZE_DEBOUNCE_MS = 90;
  const FIT_PROPS = ['width', 'height', 'overflow', 'transform-origin', 'transform'];
  const fitRAF = window.requestAnimationFrame ? window.requestAnimationFrame.bind(window) : null;
  const fitCancelRAF = window.cancelAnimationFrame ? window.cancelAnimationFrame.bind(window) : null;
  const fitSetTimeout = window.setTimeout.bind(window);
  const fitClearTimeout = window.clearTimeout.bind(window);
  let rafId = 0;
  let resizeTimer = 0;
  let origStyles = null;
  let lastSizeKey = '';
  let lastBodyW = -1;
  let lastBodyH = -1;
  let bodyObs = null;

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

  const applyFit = (fromResize) => {
    rafId = 0;
    const docEl = document.documentElement;
    const body = document.body;
    if (!docEl || !body) return;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    if (vw <= 0 || vh <= 0) return;

    const sizeKey = vw + 'x' + vh;
    if (fromResize && sizeKey === lastSizeKey) return;
    lastSizeKey = sizeKey;

    if (origStyles) {
      restoreStyles(docEl, origStyles);
    } else {
      origStyles = snapshotStyles(docEl);
    }

    docEl.style.setProperty('overflow', 'hidden', 'important');
    const { rawW, rawH } = measureNaturalSize(docEl, body);
    if (rawW <= vw + 2 && rawH <= vh + 2) {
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

  const scheduleFit = (fromResize) => {
    if (rafId && fitCancelRAF) fitCancelRAF(rafId);
    if (fitRAF) {
      rafId = fitRAF(() => applyFit(fromResize));
    } else {
      applyFit(fromResize);
    }
  };

  const ensureBodyObserver = () => {
    if (bodyObs || !document.body || typeof ResizeObserver !== 'function') return;
    try {
      bodyObs = new ResizeObserver((entries) => {
        const entry = entries[0];
        if (!entry) return;
        const bw = Math.round(entry.contentRect.width);
        const bh = Math.round(entry.contentRect.height);
        if (bw === lastBodyW && bh === lastBodyH) return;
        lastBodyW = bw;
        lastBodyH = bh;
        scheduleFit(false);
      });
      bodyObs.observe(document.body);
    } catch (_) {}
  };

  const scheduleResizeFit = () => {
    if (resizeTimer) fitClearTimeout(resizeTimer);
    resizeTimer = fitSetTimeout(() => {
      resizeTimer = 0;
      scheduleFit(true);
    }, RESIZE_DEBOUNCE_MS);
  };

  window.addEventListener('mh-fit-now', () => {
    ensureBodyObserver();
    applyFit(false);
  });

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', () => {
      ensureBodyObserver();
      scheduleFit(false);
    }, { once: true });
  } else {
    ensureBodyObserver();
    scheduleFit(false);
  }
  window.addEventListener('load', () => {
    ensureBodyObserver();
    scheduleFit(false);
    fitSetTimeout(() => scheduleFit(false), 120);
  }, { once: true });
  window.addEventListener('resize', scheduleResizeFit);
  if (document.fonts && document.fonts.ready) {
    document.fonts.ready.then(() => {
      ensureBodyObserver();
      scheduleFit(false);
    }).catch(() => {});
  }
})();`;

const SANDBOX_THUMBNAIL_STYLE = `<style data-mh-preview-ctrl="1">html[data-mh-paused="1"],html[data-mh-paused="1"] *,html[data-mh-paused="1"] *::before,html[data-mh-paused="1"] *::after{animation-play-state:paused !important;transition-duration:0s !important;transition-delay:0s !important;will-change:auto !important;backdrop-filter:none !important;-webkit-backdrop-filter:none !important;}</style>`;

const SANDBOX_THUMBNAIL_CONTROL_SCRIPT = `(() => {
  const CTRL_MSG = '${DEGRADE_PREVIEW_CONTROL_MSG}';
  const SETTLED_MSG = '${DEGRADE_PREVIEW_SETTLED_MSG}';
  const SETTLE_FRAMES = 4;
  const SETTLE_DEADLINE_MS = 320;
  const nativeRAF = globalThis.requestAnimationFrame ? globalThis.requestAnimationFrame.bind(globalThis) : null;
  const nativeCancelRAF = globalThis.cancelAnimationFrame ? globalThis.cancelAnimationFrame.bind(globalThis) : null;
  const nativeSetInterval = globalThis.setInterval.bind(globalThis);
  const nativeClearInterval = globalThis.clearInterval.bind(globalThis);
  const nativeSetTimeout = globalThis.setTimeout.bind(globalThis);
  const nativeClearTimeout = globalThis.clearTimeout.bind(globalThis);

  let paused = false;
  let desiredPaused = true;
  let settled = false;
  let settleStarted = false;
  let deadlineTimer = 0;

  let nextRafId = 1;
  const rafEntries = new Map();
  let nextIntervalId = 1;
  const intervalEntries = new Map();
  let nextTimeoutId = 1;
  const timeoutEntries = new Map();
  const pausedSvgs = new WeakSet();
  const pausedWebAnims = new WeakSet();

  const scheduleNativeRaf = (id, entry) => {
    if (!nativeRAF || entry.nativeId != null) return;
    entry.nativeId = nativeRAF((ts) => {
      rafEntries.delete(id);
      if (paused) {
        entry.nativeId = null;
        rafEntries.set(id, entry);
        return;
      }
      try { entry.cb(ts); } catch (_) {}
    });
  };

  globalThis.requestAnimationFrame = (cb) => {
    if (typeof cb !== 'function') return 0;
    const id = nextRafId++;
    const entry = { cb, nativeId: null };
    rafEntries.set(id, entry);
    if (!paused) scheduleNativeRaf(id, entry);
    return id;
  };

  globalThis.cancelAnimationFrame = (id) => {
    const entry = rafEntries.get(id);
    if (!entry) return;
    rafEntries.delete(id);
    if (entry.nativeId != null && nativeCancelRAF) nativeCancelRAF(entry.nativeId);
  };

  const startNativeInterval = (id, entry) => {
    if (entry.nativeId != null) return;
    entry.nativeId = nativeSetInterval(() => {
      if (paused) return;
      try { entry.fn.apply(globalThis, entry.args); } catch (_) {}
    }, entry.delay);
  };

  globalThis.setInterval = (fn, delay, ...args) => {
    const id = nextIntervalId++;
    if (typeof fn !== 'function') return id;
    const entry = { fn, delay: Number(delay) || 0, args, nativeId: null };
    intervalEntries.set(id, entry);
    if (!paused) startNativeInterval(id, entry);
    return id;
  };

  globalThis.clearInterval = (id) => {
    const entry = intervalEntries.get(id);
    if (!entry) return;
    intervalEntries.delete(id);
    if (entry.nativeId != null) nativeClearInterval(entry.nativeId);
  };

  const startNativeTimeout = (id, entry) => {
    if (entry.nativeId != null) return;
    entry.nativeId = nativeSetTimeout(() => {
      timeoutEntries.delete(id);
      if (paused) {
        entry.nativeId = null;
        timeoutEntries.set(id, entry);
        return;
      }
      try { entry.fn.apply(globalThis, entry.args); } catch (_) {}
    }, entry.delay);
  };

  globalThis.setTimeout = (fn, delay, ...args) => {
    const id = nextTimeoutId++;
    if (typeof fn !== 'function') return id;
    const entry = { fn, delay: Number(delay) || 0, args, nativeId: null };
    timeoutEntries.set(id, entry);
    if (!paused) startNativeTimeout(id, entry);
    return id;
  };

  globalThis.clearTimeout = (id) => {
    const entry = timeoutEntries.get(id);
    if (!entry) return;
    timeoutEntries.delete(id);
    if (entry.nativeId != null) nativeClearTimeout(entry.nativeId);
  };

  const syncDomAnimations = (shouldPause) => {
    const docEl = document.documentElement;
    if (docEl) {
      if (shouldPause) docEl.setAttribute('data-mh-paused', '1');
      else docEl.removeAttribute('data-mh-paused');
    }
    try {
      const svgs = document.querySelectorAll('svg');
      for (let i = 0; i < svgs.length; i++) {
        const svg = svgs[i];
        if (shouldPause) {
          if (typeof svg.pauseAnimations === 'function') {
            const alreadyPaused = typeof svg.animationsPaused === 'function' && svg.animationsPaused();
            if (!alreadyPaused) {
              svg.pauseAnimations();
              pausedSvgs.add(svg);
            }
          }
        } else if (pausedSvgs.has(svg)) {
          pausedSvgs.delete(svg);
          if (typeof svg.unpauseAnimations === 'function') svg.unpauseAnimations();
        }
      }
    } catch (_) {}
    try {
      if (typeof document.getAnimations === 'function') {
        const anims = document.getAnimations();
        for (let i = 0; i < anims.length; i++) {
          const anim = anims[i];
          if (shouldPause) {
            if (anim.playState === 'running') {
              anim.pause();
              pausedWebAnims.add(anim);
            }
          } else if (pausedWebAnims.has(anim)) {
            pausedWebAnims.delete(anim);
            anim.play();
          }
        }
      }
    } catch (_) {}
  };

  const setPaused = (next) => {
    const flag = Boolean(next);
    if (flag === paused) {
      syncDomAnimations(flag);
      return;
    }
    paused = flag;
    syncDomAnimations(flag);
    if (flag) {
      rafEntries.forEach((entry) => {
        if (entry.nativeId != null && nativeCancelRAF) {
          nativeCancelRAF(entry.nativeId);
          entry.nativeId = null;
        }
      });
      intervalEntries.forEach((entry) => {
        if (entry.nativeId != null) {
          nativeClearInterval(entry.nativeId);
          entry.nativeId = null;
        }
      });
      timeoutEntries.forEach((entry) => {
        if (entry.nativeId != null) {
          nativeClearTimeout(entry.nativeId);
          entry.nativeId = null;
        }
      });
    } else {
      const queuedRafs = Array.from(rafEntries.entries());
      for (let i = 0; i < queuedRafs.length; i++) {
        scheduleNativeRaf(queuedRafs[i][0], queuedRafs[i][1]);
      }
      intervalEntries.forEach((entry, id) => startNativeInterval(id, entry));
      timeoutEntries.forEach((entry, id) => startNativeTimeout(id, entry));
    }
  };

  const finishSettle = () => {
    if (settled) return;
    settled = true;
    if (deadlineTimer) {
      nativeClearTimeout(deadlineTimer);
      deadlineTimer = 0;
    }
    try {
      window.dispatchEvent(new Event('mh-fit-now'));
    } catch (_) {}
    if (desiredPaused) setPaused(true);
    try {
      if (window.parent && window.parent !== window) {
        window.parent.postMessage({ type: SETTLED_MSG }, '*');
      }
    } catch (_) {}
  };

  const beginSettle = () => {
    if (settleStarted) return;
    settleStarted = true;
    deadlineTimer = nativeSetTimeout(finishSettle, SETTLE_DEADLINE_MS);
    if (!nativeRAF) {
      nativeSetTimeout(finishSettle, 80);
      return;
    }
    let left = SETTLE_FRAMES;
    const step = () => {
      if (settled) return;
      left -= 1;
      if (left <= 0) {
        finishSettle();
        return;
      }
      nativeRAF(step);
    };
    nativeRAF(step);
  };

  window.addEventListener('message', (ev) => {
    if (ev.source !== window.parent) return;
    const data = ev.data;
    if (!data || data.type !== CTRL_MSG) return;
    desiredPaused = Boolean(data.paused);
    if (!desiredPaused || settled) {
      setPaused(desiredPaused);
    }
  });

  if (document.readyState === 'complete') {
    beginSettle();
  } else {
    window.addEventListener('load', beginSettle, { once: true });
    document.addEventListener('DOMContentLoaded', () => {
      nativeSetTimeout(beginSettle, 180);
    }, { once: true });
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
  const thumbInjection = options?.thumbnailMode
    ? `${SANDBOX_THUMBNAIL_STYLE}<script>${SANDBOX_THUMBNAIL_CONTROL_SCRIPT}</script>`
    : "";
  const injection = `<meta http-equiv="Content-Security-Policy" content="${SANDBOX_CSP}"><meta name="referrer" content="no-referrer"><script>${SANDBOX_LOCKDOWN}</script>${fitScript}${thumbInjection}`;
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
