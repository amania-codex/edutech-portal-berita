// Semua berita terbit, 5.000 per berkas (urut terbaru)
import type { APIRoute } from 'astro';
import { apiGet } from '../lib/news';
import { PER_FILE, siteOrigin, w3c, xmlEscape, xmlResponse } from '../lib/seo';

export const GET: APIRoute = async ({ params, url }) => {
  const page = Number(params.page);
  if (!Number.isInteger(page) || page < 1 || page > 1000) return new Response('Tidak ditemukan', { status: 404 });
  const origin = siteOrigin(url);
  const items: any[] = await apiGet(`/news/sitemap?page=${page}&limit=${PER_FILE}`).catch(() => []);
  if (!items.length && page > 1) return new Response('Tidak ditemukan', { status: 404 });
  const body = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${items.map((n) => `  <url><loc>${xmlEscape(`${origin}/berita/${n.slug}`)}</loc><lastmod>${w3c(n.updatedAt || n.createdAt)}</lastmod></url>`).join('\n')}
</urlset>
`;
  return xmlResponse(body, 1800);
};
