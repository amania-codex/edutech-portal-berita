// Halaman umum: beranda, kategori, halaman informasi, event, video
import type { APIRoute } from 'astro';
import { apiGet, getCategories } from '../lib/news';
import { getPages, getVideos } from '../lib/site';
import { siteOrigin, xmlEscape, xmlResponse } from '../lib/seo';

export const GET: APIRoute = async ({ url }) => {
  const origin = siteOrigin(url);
  const [categories, pages, videos, events] = await Promise.all([
    getCategories().catch(() => []),
    getPages(),
    getVideos(),
    apiGet('/events').then((r) => r.data || []).catch(() => []),
  ]);
  const paths: Array<[string, string]> = [
    ['/', 'hourly'],
    ['/kategori/semua', 'hourly'],
    ...categories.map((c): [string, string] => [`/kategori/${c.slug}`, 'daily']),
    ...pages.map((p): [string, string] => [`/halaman/${p.slug}`, 'monthly']),
    ['/kontributor', 'weekly'],
    ['/event', 'weekly'],
    ...events.filter((e: any) => e.slug).map((e: any): [string, string] => [`/event/${e.slug}`, 'weekly']),
    ...(videos.length ? [['/video', 'weekly'] as [string, string]] : []),
  ];
  const body = `<?xml version="1.0" encoding="UTF-8"?>
<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">
${paths.map(([p, freq]) => `  <url><loc>${xmlEscape(origin + p)}</loc><changefreq>${freq}</changefreq></url>`).join('\n')}
</urlset>
`;
  return xmlResponse(body);
};
