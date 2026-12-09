/**
 * Ukur efektivitas blok rekomendasi (elemen ber-atribut data-reco="related|foryou|trending").
 * Tayang: minimal 30% blok terlihat ±1 detik, sekali per halaman per blok.
 * Klik: berita di dalam blok diklik. Hasilnya: CTR tiap blok di dashboard Algoritma.
 * Tidak menyimpan data pribadi (hanya jumlah per blok per hari).
 */
import { API_BASE } from './config';

const counted = new Set<string>();
const queue = new Set<string>();
const visible = new Set<HTMLElement>();

function send(body: { imp?: string[]; click?: string }) {
  // teks biasa (bukan application/json) agar tidak perlu preflight CORS; server mengurai JSON-nya
  const data = JSON.stringify(body);
  const url = `${API_BASE}/reco/track`;
  if (!navigator.sendBeacon?.(url, new Blob([data], { type: 'text/plain' }))) {
    fetch(url, { method: 'POST', body: data, keepalive: true }).catch(() => {});
  }
}

function flush() {
  if (!queue.size) return;
  const imp = [...queue];
  queue.clear();
  send({ imp });
}

if ('IntersectionObserver' in window) {
  const io = new IntersectionObserver(
    (entries) => entries.forEach((e) => (e.isIntersecting && e.intersectionRatio >= 0.3 ? visible.add(e.target as HTMLElement) : visible.delete(e.target as HTMLElement))),
    { threshold: [0, 0.3] },
  );
  document.querySelectorAll<HTMLElement>('[data-reco]').forEach((el) => io.observe(el));
  setInterval(() => {
    if (document.visibilityState !== 'visible') return;
    visible.forEach((el) => {
      const block = el.dataset.reco || '';
      // blok yang masih kosong/tersembunyi (mis. Pilihan untuk Anda sebelum terisi) belum dihitung
      if (block && !counted.has(block) && !el.hidden && el.querySelector('a')) {
        counted.add(block);
        queue.add(block);
      }
    });
  }, 1000);
  setInterval(flush, 4000);
  addEventListener('pagehide', flush);
  document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && flush());
}

document.addEventListener('click', (e) => {
  const a = (e.target as Element | null)?.closest?.('a');
  const box = a?.closest<HTMLElement>('[data-reco]');
  if (!a || !box || e.defaultPrevented) return;
  // klik dihitung meski bloknya belum sempat "tayang" (mis. langsung diklik): tayangnya ikut dicatat
  const block = box.dataset.reco || '';
  if (!counted.has(block)) {
    counted.add(block);
    queue.add(block);
  }
  flush();
  send({ click: block });
});
