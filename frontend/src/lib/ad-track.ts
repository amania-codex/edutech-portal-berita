/**
 * Hitung tayang & klik poster/iklan (elemen ber-atribut data-banner).
 * Tayang: minimal separuh poster terlihat di layar ±1 detik, sekali per halaman.
 * Header bergantian: hanya poster yang sedang tampil. Carousel: slide di luar kotak tidak terhitung.
 */
import { API_BASE } from './config';

const counted = new Set<number>();
const queue = new Set<number>();
const visible = new Set<HTMLElement>();

function send(body: { views?: number[]; click?: number }) {
  fetch(`${API_BASE}/banners/track`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
    keepalive: true,
  }).catch(() => {});
}

function showing(el: HTMLElement) {
  return !el.closest('.poster-header') || el.classList.contains('is-active');
}

function flush() {
  if (!queue.size) return;
  const views = [...queue].slice(0, 20);
  views.forEach((v) => queue.delete(v));
  send({ views });
}

if ('IntersectionObserver' in window) {
  const io = new IntersectionObserver(
    (entries) => entries.forEach((e) => (e.isIntersecting && e.intersectionRatio >= 0.5 ? visible.add(e.target as HTMLElement) : visible.delete(e.target as HTMLElement))),
    { threshold: [0, 0.5] },
  );
  document.querySelectorAll<HTMLElement>('[data-banner]').forEach((el) => io.observe(el));
  setInterval(() => {
    if (document.visibilityState !== 'visible') return;
    visible.forEach((el) => {
      const id = Number(el.dataset.banner);
      if (id > 0 && !counted.has(id) && showing(el)) {
        counted.add(id);
        queue.add(id);
      }
    });
  }, 1000);
  setInterval(flush, 4000);
  addEventListener('pagehide', flush);
  document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && flush());
}

// Klik (bukan usapan carousel: carousel membatalkan klik setelah digeser)
document.addEventListener('click', (e) => {
  const a = (e.target as Element | null)?.closest?.('a[data-banner]') as HTMLElement | null;
  if (!a || e.defaultPrevented) return;
  const id = Number(a.dataset.banner);
  if (id > 0) send({ click: id });
});
