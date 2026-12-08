import { API_BASE } from './config';

export interface SessionUser {
  id: number;
  name: string;
  email: string;
  role: string;
  avatar?: string;
}

let pending: Promise<SessionUser | null> | null = null;

/**
 * Pengguna yang sedang masuk, atau null untuk pengunjung tamu.
 * Memakai GET /api/auth/session yang selalu menjawab 200, jadi console browser
 * tidak berisi "401" untuk setiap tamu. Satu permintaan dipakai bersama oleh
 * semua komponen di halaman yang sama.
 */
export function getSessionUser(): Promise<SessionUser | null> {
  // Navbar (skrip inline) sudah memulai permintaan yang sama → pakai bersama
  const w = window as any;
  pending ??= w.__session ??= fetch(`${API_BASE}/auth/session`, { credentials: 'include', cache: 'no-store' })
    .then((r) => (r.ok ? r.json() : null))
    .then((d) => (d?.loggedIn && d.user ? (d.user as SessionUser) : null))
    .catch(() => null);
  return pending;
}

export const STAFF_ROLES = ['admin', 'editor', 'penulis', 'kontributor'];

/** ?next= dari alamat halaman, hanya jalur di situs sendiri (cegah pengalihan ke situs lain). */
export function safeNext(): string {
  const next = new URLSearchParams(location.search).get('next') || '';
  return next.startsWith('/') && !next.startsWith('//') && !/[\\\r\n]/.test(next) ? next : '';
}

/** Tujuan setelah masuk/daftar: halaman asal bila ada, selain itu dashboard (tim redaksi) atau halaman akun. */
export function afterLoginPath(role: string): string {
  return safeNext() || (STAFF_ROLES.includes(role) ? '/dashboard' : '/user');
}

/** Teruskan ?next ke tautan masuk/daftar lain di halaman (mis. "Daftar sekarang"). */
export function carryNext(selector: string) {
  const next = safeNext();
  if (!next) return;
  document.querySelectorAll<HTMLAnchorElement>(selector).forEach((a) => {
    const u = new URL(a.href, location.origin);
    u.searchParams.set('next', next);
    a.href = u.pathname + u.search;
  });
}
