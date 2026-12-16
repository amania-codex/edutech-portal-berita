/** Bagian bersama halaman akun pembaca (/user): data akun, pesan singkat, dan baris berita. */
import { api, clone, el, getJSON } from './client';
import { FALLBACK_IMAGE, assetUrl } from './news';

export interface Account {
  id: number;
  name: string;
  email: string;
  role: string;
  avatar: string;
  bio: string;
  created_at: string;
  hasPassword: boolean;
}

let me: Promise<Account> | undefined;
/** Akun yang sedang masuk (satu permintaan per halaman). Sesi habis → halaman masuk. */
export function account(): Promise<Account> {
  return (me ??= api('/auth/profile').then((res) => {
    if (res.ok) return res.json();
    if (res.status === 401) location.replace(`/login?next=${encodeURIComponent(location.pathname + location.search)}`);
    throw new Error(String(res.status));
  }));
}

let inbox: Promise<any[]> | undefined;
export const notifications = () => (inbox ??= getJSON<any[]>('/user/notifications').then((l) => l || []));

/** Angka pesan belum dibaca di menu. */
export function setUnread(n: number) {
  document.querySelectorAll<HTMLElement>('[data-unread]').forEach((b) => {
    b.hidden = n === 0;
    b.textContent = n > 99 ? '99+' : String(n);
  });
}

/** Pasang foto profil; tanpa foto (atau fotonya rusak) ikon orang tetap tampil. */
export function showAvatar(box: HTMLElement, src: string) {
  box.querySelector('img')?.remove();
  if (!src) return;
  const img = new Image();
  img.alt = '';
  img.referrerPolicy = 'no-referrer';
  img.onerror = () => img.remove();
  img.src = assetUrl(src);
  box.append(img);
}

let timer: ReturnType<typeof setTimeout>;
/** Pesan singkat di bawah layar. */
export function notify(message: string) {
  const box = el('notify') as HTMLElement;
  box.textContent = message;
  box.classList.add('show');
  clearTimeout(timer);
  timer = setTimeout(() => box.classList.remove('show'), 3500);
}

/** Pesan yang ditampilkan setelah pindah halaman. */
export const notifyNext = (message: string) => sessionStorage.setItem('akun-pesan', message);
export function showPending() {
  const message = sessionStorage.getItem('akun-pesan');
  sessionStorage.removeItem('akun-pesan');
  if (message) notify(message);
}

/** Tombol sedang bekerja: tidak bisa ditekan dua kali. */
export function busy(button: HTMLButtonElement, on: boolean) {
  button.disabled = on;
  button.toggleAttribute('data-busy', on);
}

/** Satu baris berita (templat di components/BarisBerita.astro). */
export function newsRow(item: any, meta: string, remove?: () => void): Node {
  const node = clone('baris-berita');
  (node.querySelector('a') as HTMLAnchorElement).href = `/berita/${item.news_slug}`;
  const img = node.querySelector('img')!;
  img.onerror = () => {
    img.onerror = null;
    img.src = FALLBACK_IMAGE;
  };
  img.src = assetUrl(item.news_image) || FALLBACK_IMAGE;
  node.querySelector('.row-title')!.textContent = item.news_title;
  node.querySelector('.row-meta')!.textContent = [item.news_category, meta.replaceAll(' ', '\u00a0')].filter(Boolean).join(' · ');
  const button = node.querySelector('button')!;
  if (remove) {
    button.setAttribute('aria-label', `Hapus: ${item.news_title}`);
    button.addEventListener('click', remove);
  } else button.remove();
  return node;
}
