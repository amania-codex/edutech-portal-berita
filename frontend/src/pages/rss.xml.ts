// RSS 50 berita terbaru (untuk agregator berita & pembaca RSS)
import type { APIRoute } from 'astro';
import { getNews } from '../lib/news';
import { getSettings, DEFAULT_DESCRIPTION } from '../lib/site';
import { SITE_NAME, siteOrigin, xmlEscape } from '../lib/seo';

export const GET: APIRoute = async ({ url }) => {
  const origin = siteOrigin(url);
  const [news, settings] = await Promise.all([getNews('/news?limit=50&lite=1').catch(() => []), getSettings()]);
  const body = `<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom">
<channel>
  <title>${xmlEscape(SITE_NAME)}</title>
  <link>${origin}/</link>
  <description>${xmlEscape(settings.site_description || DEFAULT_DESCRIPTION)}</description>
  <language>id</language>
  <atom:link href="${origin}/rss.xml" rel="self" type="application/rss+xml" />
${news
  .map(
    (n) => `  <item>
    <title>${xmlEscape(n.title)}</title>
    <link>${xmlEscape(`${origin}/berita/${n.slug}`)}</link>
    <guid isPermaLink="true">${xmlEscape(`${origin}/berita/${n.slug}`)}</guid>
    <pubDate>${new Date(n.createdAt).toUTCString()}</pubDate>
    ${n.category ? `<category>${xmlEscape(n.category)}</category>` : ''}
    <description>${xmlEscape(n.excerpt || '')}</description>
    ${n.imageUrl ? `<enclosure url="${xmlEscape(n.imageUrl)}" type="image/jpeg" length="0" />` : ''}
  </item>`,
  )
  .join('\n')}
</channel>
</rss>
`;
  return new Response(body, { headers: { 'Content-Type': 'application/rss+xml; charset=utf-8', 'Cache-Control': 'public, max-age=600' } });
};
