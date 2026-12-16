/**
 * Semua pesan galat di situs tampil sebagai modal di tengah layar (responsif, terang/gelap).
 *
 * Dipasang sekali di setiap layout. Yang ditangani otomatis:
 *  - alert(...)                         → modal
 *  - kotak galat di halaman yang muncul  → dipindah ke modal (id berakhiran "-error", #error-msg,
 *    .msg-error, .alert-err, .alert-error, [data-error])
 *  - server tidak bisa dihubungi / galat 5xx pada fetch → modal
 * Kode baru cukup memanggil showError(pesan) atau window.showErrorModal(pesan).
 */

import { askConfirm } from './confirm-modal';

const ERROR_SELECTOR = '[id$="-error"], #error-msg, .msg-error, .alert-err, .alert-error, [data-error]';
const HIDE_CLASS = 'em-promoted';

const css = `
.em-overlay{position:fixed;inset:0;z-index:2147483000;display:flex;align-items:center;justify-content:center;padding:16px;background:rgba(15,23,42,.55);animation:em-fade .15s ease}
.em-box{width:min(420px,100%);max-height:calc(100vh - 32px);overflow:auto;box-sizing:border-box;padding:24px 22px 20px;border-radius:16px;background:var(--color-bg-card,#fff);color:var(--color-text-primary,#0f172a);border:1px solid var(--color-border,#e2e8f0);box-shadow:0 24px 64px rgba(0,0,0,.3);text-align:center;font-family:var(--font-sans,system-ui,sans-serif);animation:em-pop .18s ease}
.em-icon{width:52px;height:52px;margin:0 auto 12px;border-radius:50%;display:grid;place-items:center;background:rgba(239,68,68,.12);color:#ef4444;font-size:26px;font-weight:800;line-height:1}
.em-title{margin:0 0 8px;font-size:18px;font-weight:800;color:inherit}
.em-msg{margin:0;font-size:14.5px;line-height:1.6;color:var(--color-text-secondary,#475569);white-space:pre-line;overflow-wrap:anywhere}
.em-msg+.em-msg{margin-top:8px;padding-top:8px;border-top:1px dashed var(--color-border,#e2e8f0)}
.em-btn{margin-top:18px;min-width:140px;padding:11px 20px;border:0;border-radius:10px;background:var(--color-accent,#f97316);color:#fff;font:inherit;font-size:14px;font-weight:700;cursor:pointer}
.em-btn:focus-visible{outline:3px solid rgba(249,115,22,.45);outline-offset:2px}
.${HIDE_CLASS}{display:none!important}
@media (max-width:480px){.em-box{padding:20px 16px 16px;border-radius:14px}.em-btn{width:100%}.em-title{font-size:17px}}
@media (prefers-reduced-motion:reduce){.em-overlay,.em-box{animation:none}}
@keyframes em-fade{from{opacity:0}to{opacity:1}}
@keyframes em-pop{from{opacity:0;transform:translateY(8px) scale(.98)}to{opacity:1;transform:none}}
`;

let overlay: HTMLDivElement | null = null;
let lastFocus: Element | null = null;
let lastShown = { text: '', at: 0 };

function ensureStyle() {
  if (document.getElementById('em-style')) return;
  const style = document.createElement('style');
  style.id = 'em-style';
  style.textContent = css;
  document.head.append(style);
}

function close() {
  overlay?.remove();
  overlay = null;
  document.removeEventListener('keydown', onKey, true);
  if (lastFocus instanceof HTMLElement) lastFocus.focus({ preventScroll: true });
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    e.preventDefault();
    close();
  } else if (e.key === 'Tab' && overlay) {
    // fokus tetap di dalam modal
    e.preventDefault();
    overlay.querySelector<HTMLButtonElement>('.em-btn')?.focus();
  }
}

/** Tampilkan pesan galat di modal tengah layar. Pesan yang sama berturut-turut tidak diulang. */
export function showError(message: unknown, title = 'Terjadi Kesalahan') {
  const text = String(message ?? '').trim() || 'Terjadi kesalahan. Silakan coba lagi.';
  const now = Date.now();
  if (text === lastShown.text && now - lastShown.at < 800) return;
  lastShown = { text, at: now };
  ensureStyle();

  if (overlay) {
    // modal sudah terbuka: tambahkan pesan (maks. 3) bila berbeda
    const box = overlay.querySelector('.em-box')!;
    const msgs = [...box.querySelectorAll('.em-msg')];
    if (msgs.some((m) => m.textContent === text)) return;
    if (msgs.length >= 3) msgs[0].remove();
    const p = document.createElement('p');
    p.className = 'em-msg';
    p.textContent = text;
    box.querySelector('.em-btn')!.before(p);
    return;
  }

  lastFocus = document.activeElement;
  overlay = document.createElement('div');
  overlay.className = 'em-overlay';
  overlay.setAttribute('data-error-modal', '');
  const box = document.createElement('div');
  box.className = 'em-box';
  box.setAttribute('role', 'alertdialog');
  box.setAttribute('aria-modal', 'true');
  box.setAttribute('aria-labelledby', 'em-title');
  box.setAttribute('aria-describedby', 'em-msg');
  const icon = document.createElement('div');
  icon.className = 'em-icon';
  icon.setAttribute('aria-hidden', 'true');
  icon.textContent = '!';
  const h = document.createElement('h2');
  h.className = 'em-title';
  h.id = 'em-title';
  h.textContent = title;
  const p = document.createElement('p');
  p.className = 'em-msg';
  p.id = 'em-msg';
  p.textContent = text;
  const btn = document.createElement('button');
  btn.type = 'button';
  btn.className = 'em-btn';
  btn.textContent = 'Tutup';
  btn.addEventListener('click', close);
  box.append(icon, h, p, btn);
  overlay.append(box);
  overlay.addEventListener('click', (e) => {
    if (e.target === overlay) close();
  });
  document.body.append(overlay);
  document.addEventListener('keydown', onKey, true);
  btn.focus({ preventScroll: true });
}

export const closeErrorModal = close;

// ---------- kotak galat di halaman → modal ----------
const ignore = new WeakMap<Element, number>(); // perubahan class yang kita buat sendiri

function setHidden(el: Element, hide: boolean) {
  if (el.classList.contains(HIDE_CLASS) === hide) return;
  ignore.set(el, (ignore.get(el) || 0) + 1);
  el.classList.toggle(HIDE_CLASS, hide);
}

function promote(el: Element) {
  setHidden(el, false);
  const visible = (el as HTMLElement).offsetParent !== null || getComputedStyle(el).position === 'fixed';
  const text = (el.textContent || '').replace(/\s+/g, ' ').trim();
  const style = getComputedStyle(el);
  if (visible && text && style.display !== 'none' && style.visibility !== 'hidden') {
    showError(text);
    setHidden(el, true);
  }
}

function errorElementOf(node: Node | null): Element | null {
  const el = node instanceof Element ? node : node?.parentElement || null;
  return el?.closest(ERROR_SELECTOR) || null;
}

function watch() {
  document.querySelectorAll(ERROR_SELECTOR).forEach(promote);
  new MutationObserver((records) => {
    const touched = new Set<Element>();
    for (const r of records) {
      if (r.type === 'attributes' && r.attributeName === 'class' && r.target instanceof Element) {
        const n = ignore.get(r.target) || 0;
        if (n > 0) {
          ignore.set(r.target, n - 1);
          continue;
        }
      }
      const el = errorElementOf(r.target);
      if (el) touched.add(el);
      r.addedNodes.forEach((n) => {
        if (n instanceof Element) {
          if (n.matches(ERROR_SELECTOR)) touched.add(n);
          n.querySelectorAll?.(ERROR_SELECTOR).forEach((x) => touched.add(x));
        }
      });
    }
    touched.forEach(promote);
  }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['class', 'style', 'hidden'] });
}

// ---------- fetch: server tak terjangkau / galat 5xx ----------
// Permintaan latar belakang (penghitung, status) tidak perlu mengganggu pengunjung
const QUIET = /\/(view|engagement|news\/for-you|reco\/track|banners\/track|user\/history|auth\/google\/status|auth\/me|auth\/profile|auth\/session|user\/recommendations|user\/newsletter|user\/bookmarks\/\d+|news\/assist|news\/best-time|news\/\d+\/next|search\/suggest|headlines\/(?:active|track))(\?|$)/;

function wrapFetch() {
  const original = window.fetch.bind(window);
  window.fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
    const quiet = QUIET.test(url.split('#')[0]);
    try {
      const res = await original(input, init);
      if (res.status >= 500 && !quiet) showError(`Server sedang mengalami gangguan (kode ${res.status}). Silakan coba beberapa saat lagi.`);
      return res;
    } catch (err) {
      if (!quiet && (err as Error)?.name !== 'AbortError') showError('Tidak dapat terhubung ke server. Periksa koneksi internet Anda, lalu coba lagi.');
      throw err;
    }
  };
}

declare global {
  interface Window {
    showErrorModal: typeof showError;
    /** Konfirmasi lewat modal situs (pengganti confirm() bawaan browser) */
    askConfirm: typeof askConfirm;
    __errorModalReady?: boolean;
  }
}

if (typeof window !== 'undefined' && !window.__errorModalReady) {
  window.__errorModalReady = true;
  window.showErrorModal = showError;
  window.askConfirm = askConfirm;
  window.alert = (message?: unknown) => showError(message);
  wrapFetch();
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', watch);
  else watch();
}
