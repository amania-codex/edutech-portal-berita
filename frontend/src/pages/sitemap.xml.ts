// Indeks sitemap: halaman umum + berita (5.000 per berkas) + Google News
import type { APIRoute } from 'astro';
import { FETCH_BASE } from '../lib/news';
import { PER_FILE, siteOrigin, xmlResponse } from '../lib/seo';



export const GET: APIRoute = async ({ url }) => {
  const origin = siteOrigin(url);
  let total = 0;
  try {
    const res = await fetch(`${FETCH_BASE}/news/sitemap?limit=1`);
    total = Number(res.headers.get('X-Total-Count') || 0);
  } catch {}
  const files = ['/sitemap-halaman.xml', '/news-sitemap.xml'];
  for (let i = 1; i <= Math.max(1, Math.ceil(total / PER_FILE)); i++) files.push(`/sitemap-berita-${i}.xml`);
  const body = `<?xml version="1.0" encoding="UTF-8"?>
<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${files.map((f) => `  <sitemap><loc>${origin}${f}</loc></sitemap>`).join('\n')}
</sitemapindex>
`;
  return xmlResponse(body);
};
