/**
 * Sinyal pembaca di browser.
 *
 * 1. Riwayat baca lokal — daftar berita yang pernah dibuka di perangkat ini (maks. 50), disimpan di
 *    localStorage milik pembaca sendiri. Hanya dikirim ke server saat meminta "Pilihan untuk Anda"
 *    dan tidak disimpan server. Bisa dihapus pembaca kapan saja (clearReadHistory).
 * 2. Kualitas baca — waktu baca aktif (tab terlihat & pembaca masih berinteraksi) dan seberapa jauh
 *    isi berita digulir. Dikirim sekali saat pembaca meninggalkan halaman (sendBeacon).
 *    Rumusnya sama dengan backend/nlp/engagement.go.
 */
import { API_BASE } from "./config";

const KEY = "readHistory";
const MAX = 50;

export type ReadEntry = { id: number; t: number; q: number };

export function readHistory(): ReadEntry[] {
  try {
    const list = JSON.parse(localStorage.getItem(KEY) || "[]");
    return Array.isArray(list) ? list.filter((e) => e && Number.isInteger(e.id) && e.id > 0) : [];
  } catch {
    return [];
  }
}

function save(list: ReadEntry[]) {
  try {
    localStorage.setItem(KEY, JSON.stringify(list.slice(0, MAX)));
  } catch {}
}

/** Catat bahwa berita `id` sedang dibaca (paling baru di depan, kualitas sebelumnya dipertahankan). */
export function rememberRead(id: number) {
  const list = readHistory();
  const old = list.find((e) => e.id === id);
  save([{ id, t: Date.now(), q: old?.q || 0 }, ...list.filter((e) => e.id !== id)]);
}

function setQuality(id: number, q: number) {
  save(readHistory().map((e) => (e.id === id ? { ...e, q: Math.max(e.q || 0, q) } : e)));
}

export function clearReadHistory() {
  try {
    localStorage.removeItem(KEY);
  } catch {}
}

/** Skor kualitas satu kunjungan 0..1 (sama dengan nlp.ReadQuality di backend). */
export function readQuality(seconds: number, depth: number, expectedSec: number) {
  const exp = Math.max(30, expectedSec);
  const t = seconds >= 5 ? Math.min(1, seconds / (0.6 * exp)) : 0;
  return 0.5 * t + 0.5 * Math.max(0, Math.min(1, depth));
}

/**
 * Ukur waktu baca aktif & kedalaman gulir isi berita, lalu laporkan sekali saat pembaca pergi
 * (pindah tab, menutup, atau membuka halaman lain).
 */
export function trackReading(newsId: number, content: HTMLElement | null, readTimeMin: number) {
  if (!newsId || !content) return;
  const IDLE = 30_000; // tanpa interaksi > 30 detik dianggap tidak sedang membaca
  // uji A/B judul: pembaca datang dari kartu dengan varian judul tertentu (lib/headline-ab.ts); dipakai sekali
  let hv: number | undefined;
  try {
    const v = sessionStorage.getItem(`hvc:${newsId}`);
    sessionStorage.removeItem(`hvc:${newsId}`);
    if (v === "0" || v === "1") hv = Number(v);
  } catch {}
  let active = 0;
  let lastInput = Date.now();
  let depth = 0;
  let sent = false;

  const measure = () => {
    const r = content.getBoundingClientRect();
    if (r.height <= 0) return;
    const seen = (window.innerHeight - r.top) / r.height;
    depth = Math.max(depth, Math.min(1, Math.max(0, seen)));
  };
  const touch = () => {
    lastInput = Date.now();
  };
  addEventListener("scroll", () => (touch(), measure()), { passive: true });
  for (const ev of ["pointermove", "pointerdown", "keydown", "touchstart", "wheel"]) addEventListener(ev, touch, { passive: true });
  measure();
  const timer = setInterval(() => {
    if (document.visibilityState === "visible" && Date.now() - lastInput < IDLE) active++;
  }, 1000);

  const send = () => {
    if (sent) return;
    sent = true;
    clearInterval(timer);
    measure();
    setQuality(newsId, readQuality(active, depth, readTimeMin * 60));
    // teks biasa (bukan application/json) agar tidak perlu preflight CORS; server mengurai JSON-nya
    const body = JSON.stringify({ s: active, d: Math.round(depth * 1000) / 1000, ...(hv === undefined ? {} : { hv }) });
    const url = `${API_BASE}/news/${newsId}/engagement`;
    if (!navigator.sendBeacon?.(url, new Blob([body], { type: "text/plain" }))) {
      fetch(url, { method: "POST", body, keepalive: true, credentials: "include" }).catch(() => {});
    }
  };
  document.addEventListener("visibilitychange", () => {
    if (document.visibilityState === "hidden") send();
  });
  addEventListener("pagehide", send);
}
