/**
 * Konfirmasi tindakan (hapus, kembalikan versi, dst.) memakai modal situs, bukan confirm() bawaan browser.
 *
 *   if (!(await askConfirm({ title: 'Hapus video?', message: `"${v.title}" dihapus dari situs.` }))) return;
 *
 * Mengembalikan true bila tombol konfirmasi diklik; false bila Batal, ✕, klik di luar, atau Esc.
 * Responsif, mengikuti tema terang/gelap, fokus tetap di dalam modal.
 */

export interface ConfirmOptions {
  title: string;
  message?: string;
  /** Baris keterangan tambahan (ditampilkan sebagai daftar) */
  details?: string[];
  /** Nama & keterangan kecil yang disorot di atas pesan, mis. nama akun + email */
  subject?: { name: string; note?: string };
  confirmText?: string;
  cancelText?: string;
  /** Tombol merah untuk tindakan yang menghapus (bawaan: true) */
  danger?: boolean;
}

const css = `
.cm-overlay{position:fixed;inset:0;z-index:2147482000;display:flex;align-items:center;justify-content:center;padding:16px;background:rgba(15,23,42,.55);animation:cm-fade .15s ease}
.cm-box{width:min(440px,100%);max-height:calc(100vh - 32px);overflow:auto;box-sizing:border-box;padding:24px 22px 20px;border-radius:16px;background:var(--color-bg-card,#fff);color:var(--color-text-primary,#0f172a);border:1px solid var(--color-border,#e2e8f0);box-shadow:0 24px 64px rgba(0,0,0,.3);font-family:var(--font-sans,system-ui,sans-serif);animation:cm-pop .18s ease}
.cm-head{display:flex;align-items:center;gap:12px;margin-bottom:12px}
.cm-icon{flex:0 0 44px;height:44px;border-radius:50%;display:grid;place-items:center;font-size:20px;font-weight:800;line-height:1;background:rgba(249,115,22,.12);color:var(--color-accent,#f97316)}
.cm-danger .cm-icon{background:rgba(220,38,38,.12);color:#dc2626}
.cm-title{margin:0;font-size:18px;font-weight:800;color:inherit;line-height:1.3}
.cm-subject{display:flex;flex-direction:column;gap:2px;margin:0 0 12px;padding:10px 12px;border:1px solid var(--color-border,#e2e8f0);border-radius:10px;font-size:14px;overflow-wrap:anywhere}
.cm-subject b{color:var(--color-text-primary,#0f172a)}
.cm-subject span{font-size:12.5px;color:var(--color-text-muted,#64748b)}
.cm-msg{margin:0;font-size:14.5px;line-height:1.6;color:var(--color-text-secondary,#475569);white-space:pre-line;overflow-wrap:anywhere}
.cm-list{margin:10px 0 0;padding-left:18px;display:grid;gap:4px;font-size:13px;line-height:1.5;color:var(--color-text-secondary,#475569)}
.cm-actions{display:flex;justify-content:flex-end;gap:10px;margin-top:20px}
.cm-btn{min-width:110px;padding:10px 18px;border-radius:10px;font:inherit;font-size:14px;font-weight:700;cursor:pointer;border:1px solid transparent}
.cm-cancel{background:transparent;border-color:var(--color-border,#e2e8f0);color:var(--color-text-primary,#0f172a)}
.cm-cancel:hover{background:var(--color-surface,#f1f5f9)}
.cm-ok{background:var(--color-accent,#f97316);color:#fff}
.cm-danger .cm-ok{background:#dc2626}
.cm-danger .cm-ok:hover{background:#b91c1c}
.cm-btn:focus-visible{outline:3px solid rgba(249,115,22,.45);outline-offset:2px}
@media (max-width:480px){.cm-box{padding:20px 16px 16px;border-radius:14px}.cm-actions{flex-direction:column-reverse}.cm-btn{width:100%}}
@media (prefers-reduced-motion:reduce){.cm-overlay,.cm-box{animation:none}}
@keyframes cm-fade{from{opacity:0}to{opacity:1}}
@keyframes cm-pop{from{opacity:0;transform:translateY(8px) scale(.98)}to{opacity:1;transform:none}}
`;

function ensureStyle() {
  if (document.getElementById('cm-style')) return;
  const style = document.createElement('style');
  style.id = 'cm-style';
  style.textContent = css;
  document.head.append(style);
}

const make = <K extends keyof HTMLElementTagNameMap>(tag: K, cls: string, text?: string) => {
  const n = document.createElement(tag);
  n.className = cls;
  if (text !== undefined) n.textContent = text;
  return n;
};

export function askConfirm(opts: ConfirmOptions): Promise<boolean> {
  ensureStyle();
  const danger = opts.danger !== false;
  const lastFocus = document.activeElement;
  return new Promise((resolve) => {
    const overlay = make('div', `cm-overlay${danger ? ' cm-danger' : ''}`);
    overlay.setAttribute('data-confirm-modal', '');
    const box = make('div', 'cm-box');
    box.setAttribute('role', 'alertdialog');
    box.setAttribute('aria-modal', 'true');
    box.setAttribute('aria-labelledby', 'cm-title');

    const head = make('div', 'cm-head');
    const icon = make('div', 'cm-icon', danger ? '!' : '?');
    icon.setAttribute('aria-hidden', 'true');
    const title = make('h2', 'cm-title', opts.title);
    title.id = 'cm-title';
    head.append(icon, title);
    box.append(head);

    if (opts.subject) {
      const s = make('div', 'cm-subject');
      s.append(make('b', '', opts.subject.name));
      if (opts.subject.note) s.append(make('span', '', opts.subject.note));
      box.append(s);
    }
    if (opts.message) box.append(make('p', 'cm-msg', opts.message));
    if (opts.details?.length) {
      const ul = make('ul', 'cm-list');
      for (const d of opts.details) ul.append(make('li', '', d));
      box.append(ul);
    }

    const actions = make('div', 'cm-actions');
    const cancel = make('button', 'cm-btn cm-cancel', opts.cancelText || 'Batal');
    const ok = make('button', 'cm-btn cm-ok', opts.confirmText || (danger ? 'Ya, Hapus' : 'Ya, Lanjutkan'));
    cancel.type = ok.type = 'button';
    actions.append(cancel, ok);
    box.append(actions);
    overlay.append(box);

    const done = (value: boolean) => {
      document.removeEventListener('keydown', onKey, true);
      overlay.remove();
      if (lastFocus instanceof HTMLElement) lastFocus.focus({ preventScroll: true });
      resolve(value);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); done(false); }
      else if (e.key === 'Tab') {
        // fokus berputar di antara dua tombol saja
        e.preventDefault();
        (document.activeElement === cancel ? ok : cancel).focus();
      }
    };
    cancel.addEventListener('click', () => done(false));
    ok.addEventListener('click', () => done(true));
    overlay.addEventListener('click', (e) => { if (e.target === overlay) done(false); });
    document.addEventListener('keydown', onKey, true);
    document.body.append(overlay);
    // fokus awal di Batal: Enter yang tidak disengaja tidak langsung menghapus
    cancel.focus({ preventScroll: true });
  });
}
