/**
 * SEO: alamat situs, sitemap, dan data terstruktur.
 * Di server, PUBLIC_API_URL = SITE_URL (lihat deploy/deploy.sh); saat pengembangan memakai alamat permintaan.
 */
export const SITE_NAME = 'EduTech.id';

/** Alamat berkas logo. Naikkan angkanya setiap logo diganti: browser, WhatsApp, dan Gmail menyimpan berkas lama. */
export const logoUrl = (file: string) => `/logo/${file}?v=2`;

export function siteOrigin(url: URL): string {
  const fromEnv = import.meta.env.PUBLIC_API_URL as string | undefined;
  return (fromEnv || url.origin).replace(/\/$/, '');
}

export const xmlEscape = (s: string) =>
  String(s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;').replace(/'/g, '&apos;');

/** Waktu dalam format W3C (ISO 8601) untuk sitemap. */
export const w3c = (d: string | Date) => new Date(d).toISOString();

export function xmlResponse(body: string, maxAge = 600): Response {
  return new Response(body, {
    headers: { 'Content-Type': 'application/xml; charset=utf-8', 'Cache-Control': `public, max-age=${maxAge}` },
  });
}

/** JSON-LD aman disisipkan ke <script>: "<" di-escape agar tidak bisa menutup tag. */
export const jsonLd = (data: unknown) => JSON.stringify(data).replace(/</g, '\\u003c');

/** Jumlah berita per berkas sitemap (batas Google 50.000; dibuat kecil agar cepat). */
export const PER_FILE = 5000;
