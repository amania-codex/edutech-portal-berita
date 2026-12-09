/**
 * Uji A/B judul (lihat backend handlers/headline_ab.go).
 *
 * Untuk berita yang punya judul alternatif, browser memilih varian judul dengan Thompson Sampling:
 * ambil satu sampel Beta(1 + baca berkualitas, 1 + tayang − baca berkualitas) untuk tiap varian,
 * pakai yang terbesar. Pilihan disimpan selama sesi agar pembaca melihat judul yang sama di semua halaman.
 * Judul di tautan ke berita itu diganti (hanya teks yang sama persis dengan judul utama).
 *
 * Dicatat (tanpa data pribadi): tayang kartu (≥ 50% terlihat ±1 detik, sekali per halaman) & klik.
 * Saat pembaca lalu meninggalkan berita, laporan kualitas bacanya membawa varian ini (lib/reader.ts).
 */
import { API_BASE } from './config';

type Variant = { impressions: number; clicks: number; goodReads: number };
type Exp = { id: number; slug: string; title: string; alt: string; variants: [Variant, Variant] };

const CACHE = 'hl:active';
const TTL = 30_000;

function store(): Storage | null {
  try {
    return sessionStorage;
  } catch {
    return null;
  }
}

async function activeExperiments(): Promise<Exp[]> {
  const ss = store();
  try {
    const c = JSON.parse(ss?.getItem(CACHE) || 'null');
    if (c && Date.now() - c.at < TTL && Array.isArray(c.list)) return c.list;
  } catch {}
  try {
    const res = await fetch(`${API_BASE}/headlines/active`);
    if (!res.ok) return [];
    const list = await res.json();
    if (!Array.isArray(list)) return [];
    ss?.setItem(CACHE, JSON.stringify({ at: Date.now(), list }));
    return list;
  } catch {
    return [];
  }
}

// Gamma (Marsaglia–Tsang) → Beta(a, b) = X / (X + Y)
function gauss(): number {
  let u = 0;
  while (!u) u = Math.random();
  return Math.sqrt(-2 * Math.log(u)) * Math.cos(2 * Math.PI * Math.random());
}
function gamma(k: number): number {
  if (k < 1) return gamma(k + 1) * Math.pow(Math.random() || 1e-12, 1 / k);
  const d = k - 1 / 3;
  const c = 1 / Math.sqrt(9 * d);
  for (;;) {
    let x: number, v: number;
    do {
      x = gauss();
      v = 1 + c * x;
    } while (v <= 0);
    v = v * v * v;
    const u = Math.random();
    if (u < 1 - 0.0331 * x ** 4 || Math.log(u) < 0.5 * x * x + d * (1 - v + Math.log(v))) return d * v;
  }
}
function beta(a: number, b: number): number {
  const x = gamma(a);
  return x / (x + gamma(b));
}
function sample(v: Variant): number {
  const imp = Math.max(0, v?.impressions || 0);
  const good = Math.min(imp, Math.max(0, v?.goodReads || 0));
  return beta(1 + good, 1 + imp - good);
}

function variantFor(e: Exp): 0 | 1 {
  const ss = store();
  const key = `hv:${e.id}`;
  const saved = ss?.getItem(key);
  if (saved === '0' || saved === '1') return Number(saved) as 0 | 1;
  const v: 0 | 1 = sample(e.variants[1]) > sample(e.variants[0]) ? 1 : 0;
  ss?.setItem(key, String(v));
  return v;
}

function slugOf(a: HTMLAnchorElement): string {
  try {
    const u = new URL(a.href, location.href);
    if (u.origin !== location.origin) return '';
    const m = u.pathname.match(/^\/berita\/([^/]+)\/?$/);
    return m ? decodeURIComponent(m[1]) : '';
  } catch {
    return '';
  }
}

/** Ganti teks judul di dalam tautan; true bila tautan ini memang memuat judul (varian mana pun). */
function applyTitle(a: HTMLAnchorElement, e: Exp, v: 0 | 1): boolean {
  const walker = document.createTreeWalker(a, NodeFilter.SHOW_TEXT);
  let found = false;
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const text = n.nodeValue || '';
    const t = text.trim();
    if (t === e.title || t === e.alt) {
      found = true;
      const want = v === 1 ? e.alt : e.title;
      if (t !== want) n.nodeValue = text.replace(t, want);
    }
  }
  if (found && a.title && (a.title === e.title || a.title === e.alt)) a.title = v === 1 ? e.alt : e.title;
  return found;
}

function send(body: object) {
  const data = JSON.stringify(body);
  const url = `${API_BASE}/headlines/track`;
  if (!navigator.sendBeacon?.(url, new Blob([data], { type: 'text/plain' }))) {
    fetch(url, { method: 'POST', body: data, keepalive: true }).catch(() => {});
  }
}

const counted = new Set<number>();
const queue = new Map<number, number>();
const visible = new Map<HTMLElement, number>(); // tautan → sejak kapan terlihat

function flush() {
  if (!queue.size) return;
  const imp = [...queue].map(([id, v]) => ({ id, v }));
  queue.clear();
  send({ imp });
}

function markImpression(id: number, v: number) {
  if (counted.has(id)) return;
  counted.add(id);
  queue.set(id, v);
}

async function run() {
  const list = await activeExperiments();
  if (!list.length) return;
  const bySlug = new Map(list.filter((e) => e?.slug && e.title && e.alt).map((e) => [e.slug, e]));
  const current = location.pathname.match(/^\/berita\/([^/]+)/)?.[1];
  const links: HTMLAnchorElement[] = [];
  document.querySelectorAll<HTMLAnchorElement>('a[href*="/berita/"]').forEach((a) => {
    const slug = slugOf(a);
    const e = bySlug.get(slug);
    if (!e || (current && decodeURIComponent(current) === slug)) return;
    const v = variantFor(e);
    if (applyTitle(a, e, v)) {
      a.dataset.hid = String(e.id);
      a.dataset.hv = String(v);
      links.push(a);
    }
  });
  if (!links.length) return;

  if ('IntersectionObserver' in window) {
    const io = new IntersectionObserver(
      (entries) =>
        entries.forEach((en) => {
          const el = en.target as HTMLElement;
          if (en.isIntersecting && en.intersectionRatio >= 0.5) {
            if (!visible.has(el)) visible.set(el, Date.now());
          } else visible.delete(el);
        }),
      { threshold: [0, 0.5] },
    );
    links.forEach((a) => io.observe(a));
    setInterval(() => {
      if (document.visibilityState !== 'visible') return;
      const now = Date.now();
      visible.forEach((since, el) => {
        if (now - since >= 1000) markImpression(Number(el.dataset.hid), Number(el.dataset.hv));
      });
    }, 500);
    setInterval(flush, 4000);
    addEventListener('pagehide', flush);
    document.addEventListener('visibilitychange', () => document.visibilityState === 'hidden' && flush());
  }

  document.addEventListener('click', (ev) => {
    const a = (ev.target as Element | null)?.closest?.<HTMLAnchorElement>('a[data-hid]');
    if (!a) return;
    const id = Number(a.dataset.hid);
    const v = Number(a.dataset.hv);
    // klik dihitung meski kartunya belum sempat "tayang": tayangnya ikut dicatat
    markImpression(id, v);
    flush();
    send({ click: { id, v } });
    try {
      sessionStorage.setItem(`hvc:${id}`, String(v)); // dibaca laporan kualitas baca di halaman berita
    } catch {}
  });
}

run();
