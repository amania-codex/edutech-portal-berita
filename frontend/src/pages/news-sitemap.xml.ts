// Sitemap Google News: berita 2 hari terakhir (maks. 1.000)
import type { APIRoute } from 'astro';
import { apiGet } from '../lib/news';
import { SITE_NAME, siteOrigin, w3c, xmlEscape, xmlResponse } from '../lib/seo';

export const GET: APIRoute = async ({ url }) => {
  const origin = siteOrigin(url);
  const items: any[] = await apiGet('/news/sitemap?hours=48&limit=1000').catch(() => []);
  const body = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9" xmlns:news="http://www.google.com/schemas/sitemap-news/0.9">
${items
  .map(
    (n) => `  <url>
    <loc>${xmlEscape(`${origin}/berita/${n.slug}`)}</loc>
    <news:news>
      <news:publication><news:name>${xmlEscape(SITE_NAME)}</news:name><news:language>id</news:language></news:publication>
      <news:publication_date>${w3c(n.createdAt)}</news:publication_date>
      <news:title>${xmlEscape(n.title)}</news:title>
    </news:news>
  </url>`,
  )
  .join('\n')}
</urlset>
`;
  return xmlResponse(body, 300);
};
