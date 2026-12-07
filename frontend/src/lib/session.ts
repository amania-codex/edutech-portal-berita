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
