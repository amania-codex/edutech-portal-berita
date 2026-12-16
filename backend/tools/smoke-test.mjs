// Uji menyeluruh API backend yang sedang berjalan (Node 22+, tanpa dependensi).
//
//   node tools/smoke-test.mjs
//   BASE_URL=http://localhost:3000 ADMIN_EMAIL=... ADMIN_PASSWORD=... node tools/smoke-test.mjs
//
// Membuat lalu menghapus data uji (hapus di sistem ini = soft delete, jadi barisnya tetap ada
// di database). Karena itu hanya boleh ke localhost; jangan dipakai pada database produksi.

const BASE = process.env.BASE_URL || 'http://localhost:3000';
if (!/^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/.test(BASE)) {
  console.error('Ditolak: skrip ini menulis data uji dan hanya boleh dijalankan ke localhost.');
  process.exit(2);
}
const ADMIN = { email: process.env.ADMIN_EMAIL || 'admin@edutech.id', password: process.env.ADMIN_PASSWORD || 'admin123' };
const run = Date.now();

for (const ev of ['uncaughtException', 'unhandledRejection']) {
  process.on(ev, (e) => {
    const text = String(e?.stack || e);
    console.log('BERHENTI: ' + text);
    if (process.env.GITHUB_ACTIONS) console.log(`::error::Uji API berhenti: ${text.split(String.fromCharCode(10)).slice(0, 4).join(' | ')}`);
    process.exit(1);
  });
}

let pass = 0;
const failures = [];
function check(name, ok, info) {
  if (ok) pass++;
  else failures.push(`${name}${info === undefined ? '' : ' → ' + JSON.stringify(info).slice(0, 300)}`);
  console.log(`${ok ? '✓' : '✗'} ${name}`);
}

async function call(method, path, opts = {}, retried = 0) {
  const { body, cookie, form, headers = {}, redirect = 'follow' } = opts;
  const res = await fetch(path.startsWith('http') ? path : BASE + path, {
    method,
    redirect,
    headers: { ...(body ? { 'Content-Type': 'application/json' } : {}), ...(cookie ? { Cookie: cookie } : {}), ...headers },
    body: form || (body ? JSON.stringify(body) : undefined),
  });
  // Batas masuk/daftar (20 per menit) bisa tersentuh karena uji ini membuat banyak akun:
  // tunggu batasnya pulih lalu ulangi, supaya hasil uji tidak bergantung pada jumlah akun uji.
  if (res.status === 429 && path.startsWith('/api/auth/') && retried < 2) {
    console.log(`  (batas ${path} tercapai, menunggu 61 detik)`);
    await new Promise((r) => setTimeout(r, 61000));
    return call(method, path, opts, retried + 1);
  }
  const text = await res.text();
  let data = null;
  try { data = JSON.parse(text); } catch { data = text; }
  return { status: res.status, data, headers: res.headers };
}
let r; // hasil panggilan terakhir (dipakai berulang)
const cookieOf = (r) => (r.headers.get('set-cookie') || '').split(';')[0];

// ---------- masuk & hak akses ----------
check('login password salah ditolak', (await call('POST', '/api/auth/login', { body: { ...ADMIN, password: 'salah-sekali' } })).status === 401);
const login = await call('POST', '/api/auth/login', { body: ADMIN });
const admin = cookieOf(login);
check('login admin', login.status === 200 && admin.startsWith('auth_token='), login.data);
check('cookie login HttpOnly', /httponly/i.test(login.headers.get('set-cookie') || ''));
const me = await call('GET', '/api/auth/profile', { cookie: admin });
check('profil admin (dipakai layout dashboard)', me.status === 200 && me.data.role === 'admin' && me.data.id > 0, me.data);
check('profil tanpa login ditolak', (await call('GET', '/api/auth/profile')).status === 401);
// Cek sesi untuk halaman publik: selalu 200 (tamu tidak memunculkan 401 di console browser)
r = await call('GET', '/api/auth/session');
check('sesi tamu: 200 & loggedIn false', r.status === 200 && r.data.loggedIn === false && !r.data.user, r.data);
check('sesi tidak di-cache', /no-store/.test(r.headers.get('cache-control') || ''));
r = await call('GET', '/api/auth/session', { cookie: admin });
check('sesi admin: loggedIn true + data pengguna', r.status === 200 && r.data.loggedIn === true && r.data.user?.role === 'admin' && r.data.user?.id === me.data.id && !('password' in r.data.user), r.data);
r = await call('GET', '/api/auth/session', { cookie: 'auth_token=eyJhbGciOiJub25lIn0.eyJ1c2VySWQiOjEsInJvbGUiOiJhZG1pbiJ9.' });
check('sesi token palsu: 200 & loggedIn false', r.status === 200 && r.data.loggedIn === false, r.data);

const email = `uji-${run}@contoh.id`;
const reg = await call('POST', '/api/auth/register', { body: { name: 'Pengguna Uji', email, password: 'rahasia123' } });
const user = cookieOf(reg);
check('daftar pengguna', reg.status === 200 && user.startsWith('auth_token='), reg.data);
check('daftar: pendaftar baru otomatis Pembaca (role user)', reg.data?.user?.role === 'user', reg.data);
check('daftar: pendaftar terbaru paling atas di Akun Redaksi', (await call('GET', '/api/admin/users?role=user', { cookie: admin })).data[0]?.email === email);
// Akun Redaksi per halaman (X-Total-Count), cari per id
{
  const p1 = await call('GET', '/api/admin/users?role=all&page=1&limit=1', { cookie: admin });
  const total = Number(p1.headers.get('x-total-count'));
  check('akun: per halaman + jumlah total', p1.status === 200 && p1.data.length === 1 && total >= 2, [p1.status, p1.data.length, total]);
  const p2 = await call('GET', '/api/admin/users?role=all&page=2&limit=1', { cookie: admin });
  check('akun: halaman 2 berisi akun lain', p2.status === 200 && p2.data.length > 0 && !p2.data.some((u) => p1.data.some((v) => v.id === u.id)), p2.data.map((u) => u.id));
  const far = await call('GET', '/api/admin/users?role=all&page=99999&limit=50', { cookie: admin });
  check('akun: halaman di luar jangkauan → kosong', far.status === 200 && far.data.length === 0);
  const big = await call('GET', '/api/admin/users?role=all&limit=100000', { cookie: admin });
  check('akun: limit kebesaran dibatasi', big.status === 200 && big.data.length <= 200);
  const one = await call('GET', `/api/admin/users?id=${reg.data.user.id}`, { cookie: admin });
  check('akun: cari per id', one.status === 200 && one.data.length === 1 && one.data[0].email === email, one.data);
}
{
  const row = (await call('GET', `/api/admin/users?role=user&q=${encodeURIComponent(email)}`, { cookie: admin })).data[0] || {};
  // waktu dikirim lengkap dengan zona waktu, supaya tampil benar dalam WIB walau server memakai UTC
  check('akun: waktu daftar & terakhir masuk berzona waktu', /(Z|[+-]\d\d:\d\d)$/.test(row.createdAt || '') && /(Z|[+-]\d\d:\d\d)$/.test(row.lastLoginAt || ''), row);
  check('daftar: langsung tercatat sudah masuk (bukan "Belum pernah")', !!row.lastLoginAt && Math.abs(Date.parse(row.lastLoginAt) - Date.now()) < 10 * 60 * 1000, row);
}
check('email ganda ditolak', (await call('POST', '/api/auth/register', { body: { name: 'Ganda', email, password: 'rahasia123' } })).status >= 400);
check('daftar: email tidak valid ditolak', (await call('POST', '/api/auth/register', { body: { name: 'Salah', email: 'bukan-email', password: 'rahasia123' } })).status === 400);
check('daftar: nama terlalu panjang ditolak', (await call('POST', '/api/auth/register', { body: { name: 'N'.repeat(101), email: `panjang-${run}@contoh.id`, password: 'rahasia123' } })).status === 400);
{
  const messy = `  Rapi-${run}@Contoh.ID `;
  const reg2 = await call('POST', '/api/auth/register', { body: { name: 'Email Rapi', email: messy, password: 'rahasia123' } });
  check('daftar: email berspasi/huruf besar diterima', reg2.status === 200, reg2.data);
  check('login: email dirapikan (spasi & huruf besar) tetap cocok', (await call('POST', '/api/auth/login', { body: { email: ` RAPI-${run}@contoh.id `, password: 'rahasia123' } })).status === 200);
}
for (const [m, p] of [['GET', '/api/admin/stats'], ['GET', '/api/admin/banners'], ['GET', '/api/comments'], ['POST', '/api/news'], ['POST', '/api/categories']]) {
  check(`${m} ${p}: tanpa login 401`, (await call(m, p, { body: m === 'POST' ? {} : undefined })).status === 401);
  check(`${m} ${p}: pengguna biasa 403`, (await call(m, p, { cookie: user, body: m === 'POST' ? {} : undefined })).status === 403);
}
check('token palsu ditolak', (await call('GET', '/api/auth/profile', { cookie: 'auth_token=eyJhbGciOiJub25lIn0.eyJ1c2VySWQiOjEsInJvbGUiOiJhZG1pbiJ9.' })).status === 401);

// ---------- kategori ----------
const catName = `Uji & Coba ${run}`;
const cat = await call('POST', '/api/categories', { cookie: admin, body: { name: catName } });
check('buat kategori, slug otomatis bersih', cat.status === 200 && cat.data.slug === `uji-coba-${run}`, cat.data);
const cat2 = await call('POST', '/api/categories', { cookie: admin, body: { name: `Kedua ${run}` } });
check('buat kategori kedua', cat2.status === 200 && cat2.data.ID > 0, cat2.data);
check('daftar kategori', (await call('GET', '/api/categories')).data.some((c) => c.name === catName));

// ---------- unggah gambar ----------
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64');
const upload = (cookie, name = 'uji.png', bytes = png) => {
  const form = new FormData();
  form.append('image', new Blob([bytes]), name);
  return call('POST', '/api/upload', { cookie, form });
};
const up = await upload(admin);
check('unggah gambar', up.status === 200 && /^\/uploads\//.test(up.data.url || ''), up.data);
const img = await fetch(BASE + up.data.url);
check('gambar unggahan bisa dibuka', img.status === 200 && /^image/.test(img.headers.get('content-type') || ''));
check('unggah tanpa login ditolak', (await upload()).status === 401);
check('unggah bukan gambar ditolak', (await upload(admin, 'x.exe', Buffer.from('MZ'))).status === 400);
check('unggah gambar palsu ditolak', (await upload(admin, 'x.png', Buffer.from('bukan gambar'))).status === 400);
// Foto WebP (umum dari HP) harus bisa diunggah
{
  const fsMod = await import('node:fs');
  const dir = new URL('../public/uploads/wp/2026/11/', import.meta.url);
  const webp = fsMod.existsSync(dir) ? fsMod.readdirSync(dir).find((f) => f.endsWith('.webp')) : null;
  if (webp) {
    const w = await upload(admin, 'foto.webp', fsMod.readFileSync(new URL(webp, dir)));
    check('unggah foto WebP', w.status === 200 && /^\/uploads\/.+\.jpg$/.test(w.data.url || ''), w.data);
  }
}


// ---------- jadwal terbit (dibuat di awal, diperiksa di akhir agar penjadwal sempat berjalan) ----------
const wibInput = (secondsFromNow) => new Date(Date.now() + secondsFromNow * 1000).toLocaleString('sv-SE', { timeZone: 'Asia/Jakarta' }).replace(' ', 'T').slice(0, 16);
check('jadwal: waktu lampau ditolak', (await call('POST', '/api/news', { cookie: admin, body: { title: `Jadwal Lampau ${run}`, content: '<p>x</p>', status: 'scheduled', publishAt: wibInput(-3600) } })).status === 400);
check('jadwal: tanpa waktu ditolak', (await call('POST', '/api/news', { cookie: admin, body: { title: `Jadwal Kosong ${run}`, content: '<p>x</p>', status: 'scheduled' } })).status === 400);
// menit berikutnya + 1 (format menit); penjadwal memeriksa tiap 30 detik
const sched = await call('POST', '/api/news', { cookie: admin, body: { title: `Berita Terjadwal ${run}`, content: '<p>Isi terjadwal.</p>', category: 'Pendidikan', status: 'scheduled', publishAt: wibInput(150) } });
const sn = sched.data.data || {};
check('jadwal: berita terjadwal dibuat', sched.status === 201 && sn.status === 'scheduled' && sn.isPublished === false && !!sn.publishAt, sched.data);
check('jadwal: belum tampil sebelum waktunya', (await call('GET', `/api/news/slug/${sn.slug}`)).status === 404);
check('jadwal: tampil di daftar dashboard (Terjadwal)', (await call('GET', '/api/news?status=scheduled&limit=100', { cookie: admin })).data.some((a) => a.ID === sn.ID));
check('ringkasan: jumlah terjadwal', (await call('GET', '/api/admin/stats', { cookie: admin })).data.news.scheduled >= 1);

// ---------- sitemap ----------
r = await call('GET', '/api/news/sitemap?limit=2');
check('sitemap: daftar berita ringkas + jumlah', r.status === 200 && r.data.length === 2 && !!r.data[0].slug && !!r.data[0].title && !r.data[0].content && Number(r.headers.get('x-total-count')) >= 2, r.data);
check('sitemap: berita terjadwal tidak ikut', !(await call('GET', '/api/news/sitemap?limit=5000')).data.some((a) => a.slug === sn.slug));

// ---------- riwayat versi ----------
const rv = (await call('POST', '/api/news', { cookie: admin, body: { title: `Versi Uji ${run}`, content: '<p>Kalimat pertama yang asli.</p>', category: 'Pendidikan', status: 'draft' } })).data.data || {};
let revs = (await call('GET', `/api/news/${rv.ID}/revisions`, { cookie: admin })).data;
check('versi: versi pertama tersimpan saat dibuat', Array.isArray(revs) && revs.length === 1 && revs[0].note === 'Versi pertama', revs);
await call('PUT', `/api/news/${rv.ID}`, { cookie: admin, body: { content: '<p>Kalimat kedua hasil suntingan.</p>' } });
await call('PUT', `/api/news/${rv.ID}`, { cookie: admin, body: { status: 'draft' } });
revs = (await call('GET', `/api/news/${rv.ID}/revisions`, { cookie: admin })).data;
check('versi: suntingan isi menambah versi (status saja tidak)', revs.length === 2 && /isi/.test(revs[0].note) && !('content' in revs[0]), revs);
const firstRev = (await call('GET', `/api/news/${rv.ID}/revisions/${revs[1].id}`, { cookie: admin })).data;
check('versi: isi versi lama bisa dibuka', firstRev.content === '<p>Kalimat pertama yang asli.</p>', firstRev);
check('versi: versi berita lain tidak bisa dibuka lewat ID ini', (await call('GET', `/api/news/${rv.ID}/revisions/999999999`, { cookie: admin })).status === 404);
r = await call('POST', `/api/news/${rv.ID}/revisions/${revs[1].id}/restore`, { cookie: admin });
check('versi: kembalikan versi lama', r.status === 200 && r.data.data.content === '<p>Kalimat pertama yang asli.</p>', r.data);
revs = (await call('GET', `/api/news/${rv.ID}/revisions`, { cookie: admin })).data;
check('versi: pengembalian tersimpan sebagai versi baru', revs.length === 3 && /Dikembalikan ke versi/.test(revs[0].note), revs.map((x) => x.note));
check('riwayat: pengembalian versi tercatat', (await call('GET', `/api/admin/activity?type=berita&target_id=${rv.ID}`, { cookie: admin })).data.some((l) => l.action === 'pulihkan'));
check('versi: tanpa login ditolak', (await call('GET', `/api/news/${rv.ID}/revisions`)).status === 401);
// ---------- berita ----------
const title = `Berita Uji ${run}`;
const make = (extra) => call('POST', '/api/news', { cookie: admin, body: { title, content: `<p>Isi&nbsp;uji &amp; coba ${'kata '.repeat(450)}</p>`, category: catName, tags: `uji${run}, Kedua Kata`, imageUrl: up.data.url, status: 'published', ...extra } });
const n = await make();
const art = n.data.data || {};
check('terbitkan berita', n.status === 201 && art.ID > 0 && art.slug === `berita-uji-${run}`, n.data);
check('slug kategori terisi', art.categorySlug === `uji-coba-${run}`, art.categorySlug);
check('waktu baca dihitung', art.readTime === 3, art.readTime);
check('ringkasan tanpa entitas HTML', /Isi uji & coba/.test(art.excerpt) && !/&nbsp;|&amp;/.test(art.excerpt), art.excerpt);
const twin = await make();
check('judul sama → slug unik', twin.status === 201 && twin.data.data.slug !== art.slug, twin.data?.data?.slug);
const draft = await make({ title: `Draft Uji ${run}`, status: 'draft' });
const draftArt = draft.data.data || {};
// Isi berita dibersihkan dari kode berbahaya, format & embed YouTube tetap
let xr = await call('POST', '/api/news', { cookie: admin, body: { title: `Uji Keamanan ${run}`, status: 'draft', content: '<p>Aman <strong>tebal</strong></p><script>alert(1)</script><img src="x" onerror="alert(1)"><a href="javascript:alert(1)">x</a><iframe src="https://situs-jahat.example/"></iframe><div class="embed"><iframe src="https://www.youtube.com/embed/aqz-KE-bpKQ" allowfullscreen></iframe></div><figure style="width:60%; text-align:center;"><img src="/uploads/a.png" alt=""></figure>' } });
{
  const html = xr.data.data?.content || '';
  check('isi berita: script/onerror/javascript:/iframe asing dibuang', xr.status === 201 && !/<script|onerror|javascript:|situs-jahat/i.test(html), html);
  check('isi berita: format, embed YouTube & ukuran foto tetap', /<strong>tebal<\/strong>/.test(html) && html.includes('youtube.com/embed/aqz-KE-bpKQ') && /width:\s*60%/.test(html), html);
  const id = xr.data.data?.ID;
  xr = await call('PUT', `/api/news/${id}`, { cookie: admin, body: { content: '<p>ubah</p><img src=x onerror=alert(2)>' } });
  check('isi berita: dibersihkan juga saat diubah', xr.status === 200 && !/onerror/i.test(xr.data.data?.content || ''), xr.data.data?.content);
  await call('DELETE', `/api/news/${id}`, { cookie: admin });
}
check('simpan draft', draft.status === 201 && draftArt.isPublished === false, draftArt.isPublished);
check('draft tersembunyi dari publik (slug)', (await call('GET', `/api/news/slug/${draftArt.slug}`)).status === 404);
check('draft tersembunyi dari publik (id)', (await call('GET', `/api/news/${draftArt.ID}`)).status === 404);
check('draft terlihat admin', (await call('GET', `/api/news/${draftArt.ID}`, { cookie: admin })).status === 200);
check('judul kosong ditolak', (await make({ title: ' ' })).status === 400);

const q = (s) => call('GET', `/api/news?${s}`);
r = await q('limit=100');
check('daftar berita publik tanpa draft', r.status === 200 && r.data.some((a) => a.ID === art.ID) && !r.data.some((a) => a.ID === draftArt.ID));
check('header X-Total-Count', Number(r.headers.get('x-total-count')) >= 2, r.headers.get('x-total-count'));
check('daftar memuat slug kategori', r.data.find((a) => a.ID === art.ID)?.categories?.includes(`uji-coba-${run}`));
r = await q('limit=1&lite=1');
check('lite tanpa konten', r.data.length === 1 && r.data[0].content === '');
const [p1, p2] = [await q('limit=1&offset=0'), await q('limit=1&offset=1')];
check('paginasi offset', p1.data[0].ID !== p2.data[0].ID);
check('limit dibatasi 100', (await q('limit=5000')).data.length <= 100);
for (const [name, s] of [['slug kategori', `category=uji-coba-${run}`], ['nama kategori', `category=${encodeURIComponent(catName)}`], ['tag', `tag=uji${run}`], ['tag berspasi', 'tag=Kedua%20Kata'], ['kata kunci', `q=${encodeURIComponent(title)}`]]) {
  r = await q(s);
  check(`filter ${name}`, r.status === 200 && r.data.some((a) => a.ID === art.ID), r.data?.length);
}
check('route kategori', (await call('GET', `/api/news/category/uji-coba-${run}`)).data.some((a) => a.ID === art.ID));
check('kata kunci tak ada → array kosong', JSON.stringify((await q('q=zzzqqq-tidak-ada')).data) === '[]');
check('kata kunci karakter khusus', (await q(`q=${encodeURIComponent(`%' OR 1=1 -- "`)}`)).status === 200);
check('publik minta status=draft → tetap terbit saja', !(await q('status=draft&limit=100')).data.some((a) => a.ID === draftArt.ID));
check('publik minta status=all → tetap terbit saja', !(await q('status=all&limit=100')).data.some((a) => a.ID === draftArt.ID));
r = await call('GET', '/api/news?status=all&limit=100', { cookie: admin });
check('admin status=all termasuk draft', r.data.some((a) => a.ID === draftArt.ID));
r = await call('GET', '/api/news?status=draft&limit=100', { cookie: admin });
check('admin status=draft hanya draft', r.data.length > 0 && r.data.every((a) => a.status === 'draft'));
for (const p of ['featured', 'trending', 'popular?days=7', `by-categories?cats=uji-coba-${run}`]) check(`GET /api/news/${p.split('?')[0]}`, (await call('GET', `/api/news/${p}`)).status === 200);
check('trending berisi (fallback terbanyak dibaca)', (await call('GET', '/api/news/trending')).data.length > 0);

const views = async () => (await call('GET', `/api/news/${art.ID}`)).data.viewCount;
const v0 = await views();
check('hitung tayangan', (await call('POST', `/api/news/${art.ID}/view`)).status === 200 && (await views()) === v0 + 1);
check('tayangan draft ditolak', (await call('POST', `/api/news/${draftArt.ID}/view`)).status === 404);
check('tayangan id ngawur ditolak', (await call('POST', '/api/news/abc/view')).status === 404);

// ---------- jam terbit terbaik ----------
{
  const catSlug = (await call('GET', `/api/news/${art.ID}`)).data.categorySlug;
  check('jam terbit: perlu login staf', (await call('GET', `/api/news/best-time?category=${catSlug}`)).status === 401);
  const bt = await call('GET', `/api/news/best-time?category=${encodeURIComponent(catSlug)}`, { cookie: admin });
  const best = bt.data?.best || [];
  check('jam terbit: profil 24 jam & 3 saran', bt.status === 200 && bt.data.hours?.length === 24 && best.length === 3, bt.data);
  check('jam terbit: tayangan kategori tercatat', bt.data.category === catSlug && bt.data.categoryViews >= 1 && bt.data.totalViews >= bt.data.categoryViews, [bt.data.category, bt.data.categoryViews]);
  check('jam terbit: saran terbaik skor 100, berjarak ≥ 2 jam', Math.abs(best[0]?.score - 100) < 1e-6 && best.every((b, i) => best.slice(i + 1).every((o) => { const d = Math.abs(b.hour - o.hour); return Math.min(d, 24 - d) >= 2; })), best);
  const wibNow = Date.now() + 7 * 3600e3;
  check('jam terbit: waktu saran = kesempatan berikutnya (WIB)', best.every((b) => {
    const t = Date.parse(b.nextAt + ':00Z');
    return Number(b.nextAt.slice(11, 13)) === b.hour && t >= wibNow + 14 * 60e3 && t <= wibNow + 24 * 3600e3 + 15 * 60e3;
  }), best.map((b) => b.nextAt));
  const curHour = new Date(wibNow).getUTCHours();
  const h = bt.data.hours;
  check('jam terbit: jam baca sekarang tercatat sebagai permintaan', h[curHour].demand > Math.min(...h.map((x) => x.demand)), h[curHour]);
}

// ---------- SQL injection lewat parameter ID ----------
for (const path of ['/api/news/1=1', '/api/news/id=id', `/api/news/${encodeURIComponent('1=1 OR 1=1')}`, '/api/news/(select(1))', '/api/events/1=1', '/api/comments/news/1=1']) {
  check(`ID bukan angka ditolak: ${path}`, (await call('GET', path)).status === 404);
}
check('ID bukan angka ditolak (daftar event)', (await call('POST', '/api/events/1=1/register', { body: { name: 'x', email: 'x@contoh.id' } })).status === 404);
for (const path of ['/api/news/1=1', '/api/comments/1=1', '/api/categories/1=1', '/api/admin/events/1=1', '/api/admin/banners/1=1']) {
  check(`hapus dengan ID bukan angka ditolak: ${path}`, (await call('DELETE', path, { cookie: admin })).status === 404);
}

// ---------- sunting ----------
r = await call('PUT', `/api/news/${art.ID}`, { cookie: admin, body: { title: `${title} Baru`, content: '<p>Pendek &amp; padat</p>', slug: `slug-baru-${run}`, category: `Kedua ${run}`, tags: 'a, b', status: 'published', imageUrl: up.data.url, isFeatured: true, isTrending: false } });
check('sunting berita', r.status === 200, r.data);
r = await call('GET', `/api/news/slug/slug-baru-${run}`);
check('slug baru aktif', r.status === 200 && r.data.title === `${title} Baru`, r.status);
check('waktu baca & ringkasan ikut berubah', r.data.readTime === 1 && r.data.excerpt === 'Pendek & padat', [r.data.readTime, r.data.excerpt]);
check('inti berita: berita pendek tanpa poin', Array.isArray(r.data.keyPoints) && r.data.keyPoints.length === 0, r.data.keyPoints);
{
  const longText = [
    'Kegiatan lomba di lapangan desa, Sabtu (21/11/2026).',
    'PURBALINGGA, EDUKATOR -- Dinas Pendidikan Kabupaten Purbalingga meluncurkan program literasi digital untuk seluruh sekolah dasar negeri di wilayah kabupaten.',
    'Program literasi digital ini melibatkan guru, murid, dan orang tua agar kemampuan membaca dan menulis di dunia digital semakin kuat.',
    'Kepala Dinas Pendidikan mengatakan program literasi digital menjadi prioritas karena murid sekolah dasar sudah akrab dengan gawai sejak kecil.',
    'Baca juga: Sekolah di Purbalingga Raih Penghargaan Literasi Tingkat Provinsi Tahun Ini.',
    'Setiap sekolah dasar akan mendapat pendampingan dari fasilitator literasi digital selama satu semester penuh tahun ini.',
    'Guru juga dilatih membuat bahan ajar digital yang menarik sehingga murid lebih semangat membaca di kelas maupun di rumah.',
    'Orang tua diharapkan ikut mendampingi anak ketika menggunakan gawai agar literasi digital berjalan seimbang dengan pendidikan karakter.',
    'Program literasi digital ini ditargetkan menjangkau lebih dari dua ratus sekolah dasar negeri pada akhir tahun depan.',
    'Dinas juga menyiapkan lomba menulis cerita pendek digital bagi murid sekolah dasar untuk memotivasi semangat berkarya.',
    'Hasil karya murid terbaik akan diterbitkan dalam bentuk buku elektronik yang dapat dibaca seluruh masyarakat secara gratis.',
  ].map((p) => `<p>${p}</p>`).join('');
  await call('PUT', `/api/news/${art.ID}`, { cookie: admin, body: { content: longText } });
  const kp = (await call('GET', `/api/news/slug/slug-baru-${run}?track=0`)).data.keyPoints || [];
  check('inti berita: 2–3 poin dari berita panjang', kp.length >= 2 && kp.length <= 3, kp);
  check('inti berita: tanpa keterangan foto, dateline, "baca juga"', kp.every((p) => !/^baca juga|EDUKATOR --|\(21\/11\/2026\)/i.test(p)), kp);
  await call('PUT', `/api/news/${art.ID}`, { cookie: admin, body: { content: '<p>Pendek &amp; padat</p>' } });
  const kp2 = (await call('GET', `/api/news/slug/slug-baru-${run}?track=0`)).data.keyPoints;
  check('inti berita: ikut diperbarui setelah disunting', Array.isArray(kp2) && kp2.length === 0, kp2);
}
r = await call('GET', `/api/news/resolve/${art.slug}`);
check('slug lama dialihkan', r.status === 200 && r.data.slug === `slug-baru-${run}`, r.data);
check('slug tak dikenal 404', (await call('GET', '/api/news/resolve/tidak-ada-sama-sekali')).status === 404);
check('pindah kategori: muncul di yang baru', (await q(`category=kedua-${run}`)).data.some((a) => a.ID === art.ID));
check('pindah kategori: hilang dari yang lama', !(await q(`category=uji-coba-${run}`)).data.some((a) => a.ID === art.ID));
check('tanda unggulan', (await call('GET', '/api/news/featured?limit=20')).data.some((a) => a.ID === art.ID));
check('slug bentrok ditolak', (await call('PUT', `/api/news/${art.ID}`, { cookie: admin, body: { slug: twin.data.data.slug } })).status === 400);
check('terbit → draft', (await call('PUT', `/api/news/${art.ID}`, { cookie: admin, body: { status: 'draft' } })).status === 200 && (await call('GET', `/api/news/${art.ID}`)).status === 404);
check('draft → terbit', (await call('PUT', `/api/news/${art.ID}`, { cookie: admin, body: { status: 'published' } })).status === 200 && (await call('GET', `/api/news/${art.ID}`)).status === 200);

r = await call('PUT', `/api/categories/${cat2.data.ID}`, { cookie: admin, body: { name: `Ganti ${run}`, slug: `ganti-${run}` } });
check('ganti nama kategori', r.status === 200 && r.data.slug === `ganti-${run}`, r.data);
r = await call('GET', `/api/news/${art.ID}`);
check('artikel ikut nama kategori baru', r.data.category === `Ganti ${run}` && r.data.categorySlug === `ganti-${run}`, [r.data.category, r.data.categorySlug]);
r = await call('GET', '/api/categories?with_count=1');
check('jumlah artikel per kategori', r.data.find((c) => c.slug === `ganti-${run}`)?.count === 1, r.data.find((c) => c.slug === `ganti-${run}`));

// ---------- komentar ----------
check('komentar tanpa login ditolak', (await call('POST', '/api/comments', { body: { news_id: art.ID, content: 'halo' } })).status === 401);
const cm = await call('POST', '/api/comments', { cookie: user, body: { news_id: art.ID, content: 'Artikel yang bagus sekali <b>x</b>' } });
check('kirim komentar', cm.status === 201, cm.data);
const reply = await call('POST', '/api/comments', { cookie: admin, body: { news_id: art.ID, content: 'Terima kasih banyak', parent_id: cm.data.data?.ID } });
check('komentar: berita belum terbit ditolak', (await call('POST', '/api/comments', { cookie: user, body: { news_id: draftArt.ID, content: 'Komentar pada draf' } })).status === 404);
check('komentar: berita tidak ada ditolak', (await call('POST', '/api/comments', { cookie: user, body: { news_id: 999999999, content: 'Komentar nyasar' } })).status === 404);
check('komentar: terlalu panjang ditolak', (await call('POST', '/api/comments', { cookie: user, body: { news_id: art.ID, content: 'a'.repeat(2001) } })).status === 400);
check('komentar: balasan ke komentar berita lain ditolak', (await call('POST', '/api/comments', { cookie: user, body: { news_id: twin.data.data?.ID, content: 'Balasan salah alamat', parent_id: cm.data.data?.ID } })).status === 400);
check('balas komentar', reply.status === 201, reply.data);
r = await call('GET', `/api/comments/news/${art.ID}`);
check('komentar tampil beserta balasan', r.status === 200 && r.data.length === 1 && r.data[0].replies?.length === 1, r.data);
check('suka komentar', (await call('POST', `/api/comments/${cm.data.data?.ID}/like`, { cookie: admin })).data.liked === true);
check('batal suka', (await call('POST', `/api/comments/${cm.data.data?.ID}/like`, { cookie: admin })).data.liked === false);
r = await call('GET', '/api/comments', { cookie: admin });
check('daftar komentar admin memuat judul berita', r.data.find((c) => c.ID === cm.data.data?.ID)?.news_title === `${title} Baru`, r.data?.[0]);

r = await call('GET', '/api/admin/stats', { cookie: admin });
check('statistik dashboard', r.status === 200 && r.data.news.total === r.data.news.published + r.data.news.draft + r.data.news.review + r.data.news.scheduled && r.data.news.draft >= 1 && r.data.comments.total >= 2, r.data);

// ---------- akun pengguna ----------
check('simpan berita', (await call('POST', '/api/user/bookmarks', { cookie: user, body: { news_id: art.ID } })).data.bookmarked === true);
check('status simpanan', (await call('GET', `/api/user/bookmarks/${art.ID}`, { cookie: user })).data.bookmarked === true);
r = await call('GET', '/api/user/bookmarks', { cookie: user });
check('daftar simpanan memuat judul', r.data[0]?.news_title === `${title} Baru` && r.data[0]?.news_slug === `slug-baru-${run}`, r.data);
check('hapus simpanan', (await call('POST', '/api/user/bookmarks', { cookie: user, body: { news_id: art.ID } })).data.bookmarked === false);
check('catat riwayat', (await call('POST', '/api/user/history', { cookie: user, body: { news_id: art.ID } })).status === 200);
r = await call('GET', '/api/user/history', { cookie: user });
check('daftar riwayat', r.data.length === 1 && r.data[0].news_title === `${title} Baru`, r.data);
check('riwayat tidak bocor ke pengguna lain', !((await call('GET', '/api/user/history', { cookie: admin })).data || []).some((h) => h.ID === r.data[0]?.ID));
check('hapus riwayat', (await call('DELETE', '/api/user/history', { cookie: user })).status === 200 && (await call('GET', '/api/user/history', { cookie: user })).data.length === 0);
r = await call('GET', '/api/user/notifications', { cookie: user });
check('notifikasi balasan masuk', r.data.some((x) => x.type === 'reply') && r.data.some((x) => x.type === 'system'), r.data.map?.((x) => x.type));
check('tandai semua dibaca', (await call('POST', '/api/user/notifications/read-all', { cookie: user })).status === 200 && (await call('GET', '/api/user/notifications', { cookie: user })).data.every((x) => x.is_read));
check('bersihkan notifikasi', (await call('DELETE', '/api/user/notifications', { cookie: user })).status === 200 && (await call('GET', '/api/user/notifications', { cookie: user })).data.length === 0);
check('ubah profil', (await call('PUT', '/api/auth/profile', { cookie: user, body: { name: 'Nama Baru', bio: 'Bio uji', avatar: '' } })).status === 200);
r = await call('GET', '/api/auth/profile', { cookie: user });
check('profil tersimpan', r.data.name === 'Nama Baru' && r.data.bio === 'Bio uji' && r.data.hasPassword === true, r.data);
check('profil: bio terlalu panjang ditolak', (await call('PUT', '/api/auth/profile', { cookie: user, body: { name: 'Nama Baru', bio: 'x'.repeat(301) } })).status === 400);
{
  const photo = async (body) => { await call('PUT', '/api/auth/profile', { cookie: user, body: { name: 'Nama Baru', bio: 'Bio uji', ...body } }); return (await call('GET', '/api/auth/profile', { cookie: user })).data.avatar; };
  check('profil: foto dipasang, dipertahankan, lalu dihapus', (await photo({ avatar: 'https://contoh.id/a.png' })) === 'https://contoh.id/a.png' && (await photo({})) === 'https://contoh.id/a.png' && (await photo({ avatar: '' })) === '');
}
check('ganti password', (await call('PUT', '/api/auth/password', { cookie: user, body: { oldPassword: 'rahasia123', newPassword: 'rahasia456' } })).status === 200);
check('password lama tak berlaku', (await call('POST', '/api/auth/login', { body: { email, password: 'rahasia123' } })).status === 401);
check('password baru berlaku', (await call('POST', '/api/auth/login', { body: { email, password: 'rahasia456' } })).status === 200);

// ---------- poster ----------
const bn = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Poster Uji', image_url: up.data.url, target_url: 'https://contoh.id', is_active: true } });
check('buat poster', bn.status === 201 && bn.data.id > 0, bn.data);
check('poster tampil publik', (await call('GET', '/api/banners')).data.some((b) => b.id === bn.data.id));
check('nonaktifkan poster', (await call('PUT', `/api/admin/banners/${bn.data.id}/toggle`, { cookie: admin })).data.is_active === false && !(await call('GET', '/api/banners')).data.some((b) => b.id === bn.data.id));
const off = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Poster Nonaktif', image_url: up.data.url, is_active: false } });
check('poster dibuat nonaktif tetap nonaktif', off.data.is_active === false && !(await call('GET', '/api/banners')).data.some((b) => b.id === off.data.id), off.data);
check('hapus poster', (await call('DELETE', `/api/admin/banners/${bn.data.id}`, { cookie: admin })).status === 200);

// jadwal tayang
const future = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Poster Nanti', image_url: up.data.url, start_at: wibInput(3600) } });
const past = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Poster Lewat', image_url: up.data.url, end_at: wibInput(-60) } });
const nowAd = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Poster Sekarang', image_url: up.data.url, target_url: 'https://contoh.id', start_at: wibInput(-3600), end_at: wibInput(3600) } });
check('poster: jadwal tayang tersimpan', future.status === 201 && !!future.data.start_at && !!past.data.end_at, [future.data, past.data]);
check('poster: selesai sebelum mulai ditolak', (await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'X', image_url: up.data.url, start_at: wibInput(7200), end_at: wibInput(3600) } })).status === 400);
r = await call('GET', '/api/banners');
check('poster: belum mulai & sudah berakhir tidak tampil, yang dalam jadwal tampil', !r.data.some((b) => b.id === future.data.id || b.id === past.data.id) && r.data.some((b) => b.id === nowAd.data.id), r.data.map((b) => b.title));
r = await call('PUT', `/api/admin/banners/${future.data.id}`, { cookie: admin, body: { title: 'Poster Nanti', image_url: up.data.url, start_at: '' } });
check('poster: hapus jadwal mulai → langsung tampil', r.status === 200 && !r.data.start_at && (await call('GET', '/api/banners')).data.some((b) => b.id === future.data.id), r.data);
// statistik tayang & klik
check('statistik: catat tayang', (await call('POST', '/api/banners/track', { body: { views: [nowAd.data.id, nowAd.data.id, future.data.id] } })).status === 204);
check('statistik: catat klik', (await call('POST', '/api/banners/track', { body: { click: nowAd.data.id } })).status === 204);
await call('POST', '/api/banners/track', { body: { views: [nowAd.data.id] } });
check('statistik: daftar kosong / terlalu banyak ditolak', (await call('POST', '/api/banners/track', { body: { views: [] } })).status === 400 && (await call('POST', '/api/banners/track', { body: { views: Array.from({ length: 21 }, (_, i) => i + 1) } })).status === 400);
await call('PUT', `/api/admin/banners/${past.data.id}/toggle`, { cookie: admin });
await call('POST', '/api/banners/track', { body: { views: [past.data.id] } });
r = await call('GET', '/api/admin/banners/stats', { cookie: admin });
{
  const s1 = r.data.banners?.find((x) => x.bannerId === nowAd.data.id);
  check('statistik: total per poster (tayang 2, klik 1)', r.status === 200 && s1?.views === 2 && s1?.clicks === 1 && s1?.title === 'Poster Sekarang', r.data);
  check('statistik: poster nonaktif tidak dihitung', !r.data.banners.some((x) => x.bannerId === past.data.id));
}
r = await call('GET', `/api/admin/banners/stats?banner_id=${nowAd.data.id}`, { cookie: admin });
check('statistik: rincian harian', r.status === 200 && r.data.days.length === 1 && r.data.days[0].views === 2 && r.data.days[0].clicks === 1, r.data);
check('statistik: hanya admin', (await call('GET', '/api/admin/banners/stats', { cookie: user })).status === 403);
for (const b of [future, past, nowAd]) await call('DELETE', `/api/admin/banners/${b.data.id}`, { cookie: admin });
r = await call('GET', '/api/admin/banners/stats', { cookie: admin });
check('statistik: poster terhapus tetap ada di laporan', r.data.banners.some((x) => x.bannerId === nowAd.data.id && x.deleted === true));

// ---------- event & tiket ----------
const evt = await call('POST', '/api/admin/events', { cookie: admin, body: { title: `Event Uji ${run}`, slug: `event-uji-${run}`, description: 'Deskripsi', venue: 'Zoom', start_time: new Date(Date.now() + 864e5).toISOString(), end_time: new Date(Date.now() + 9e7).toISOString(), quota: 1, price: 0, status: 'published', speakers: [{ name: 'Pemateri', role: 'Dosen' }] } });
check('buat event', evt.status < 300, evt.data);
r = await call('GET', '/api/events');
const ev = (r.data.data || []).find((e) => e.slug === `event-uji-${run}`);
check('daftar event', !!ev && ev.speakers?.length === 1, r.data);
check('detail event', (await call('GET', `/api/events/slug/event-uji-${run}`)).data?.data?.ID === ev?.ID);
const tick = await call('POST', `/api/events/${ev?.ID}/register`, { cookie: user, body: { name: 'Pengguna Uji', email, phone: '08', tier: 'free', total_amount: 0 } });
check('daftar event', tick.status === 200 && /^TIC-/.test(tick.data.ticket_code || ''), tick.data);
check('kuota penuh ditolak', (await call('POST', `/api/events/${ev?.ID}/register`, { body: { name: 'Lain', email: 'lain@contoh.id', tier: 'free' } })).status === 400);
r = await call('GET', '/api/user/tickets', { cookie: user });
check('tiket pengguna memuat event', r.data.data?.[0]?.event?.slug === `event-uji-${run}`, r.data);
check('pendaftaran terlihat admin', (await call('GET', '/api/admin/registrations', { cookie: admin })).data.data?.length >= 1);
check('hapus event', (await call('DELETE', `/api/admin/events/${ev?.ID}`, { cookie: admin })).status === 200);

// ---------- event lengkap: draft, WIB, biaya di server, verifikasi ----------
const evBody = (extra = {}) => ({ title: `Seminar Berbayar ${run}`, description: 'Baris satu\nBaris dua', venue: 'Aula', start_time: '2030-01-10T09:00', end_time: '2030-01-10T12:00', quota: 0, price: 25000, premium_price: 75000, status: 'draft', speakers: [{ name: 'A', role: 'x' }, { name: 'B' }], materials: [{ title: 'Slide', type: 'file', link: 'https://contoh.id/s.pdf' }], ...extra });
const bank = await call('POST', '/api/admin/bank-accounts', { cookie: admin, body: { bank_name: 'BCA', account_number: `00${run}`, account_holder: 'Edukator' } });
check('tambah rekening', bank.status === 200 && bank.data.data?.ID > 0, bank.data);
check('rekening: isian kosong ditolak', (await call('POST', '/api/admin/bank-accounts', { cookie: admin, body: { bank_name: 'BCA' } })).status === 400);
let paid = await call('POST', '/api/admin/events', { cookie: admin, body: evBody({ bank_account_ids: [bank.data.data?.ID] }) });
const paidEv = paid.data.data || {};
check('buat event berbayar (draft)', paid.status === 201 && paidEv.slug === `seminar-berbayar-${run}`, paid.data);
check('waktu event dibaca sebagai WIB', new Date(paidEv.startTime).toISOString() === '2030-01-10T02:00:00.000Z', paidEv.startTime);
check('event: selesai sebelum mulai ditolak', (await call('POST', '/api/admin/events', { cookie: admin, body: evBody({ title: `Salah ${run}`, end_time: '2030-01-10T08:00' }) })).status === 400);
check('event: tautan javascript: ditolak', (await call('POST', '/api/admin/events', { cookie: admin, body: evBody({ title: `Jahat ${run}`, certificate_link: 'javascript:alert(1)' }) })).status === 400);
check('event: slug ganda ditolak', (await call('POST', '/api/admin/events', { cookie: admin, body: evBody() })).status === 400);
check('draft: tidak ada di daftar publik', !(await call('GET', '/api/events')).data.data.some((e) => e.ID === paidEv.ID));
check('draft: daftar publik status=all tetap disembunyikan', !(await call('GET', '/api/events?status=all')).data.data.some((e) => e.ID === paidEv.ID));
check('draft: detail publik 404', (await call('GET', `/api/events/slug/${paidEv.slug}`)).status === 404);
check('draft: pendaftaran ditolak', (await call('POST', `/api/events/${paidEv.ID}/register`, { body: { name: 'X', email: 'x@contoh.id' } })).status === 404);
r = await call('GET', '/api/admin/events', { cookie: admin });
const adminEv = r.data.data?.find((e) => e.ID === paidEv.ID);
check('admin melihat draft beserta pemateri, materi, rekening', adminEv?.speakers?.length === 2 && adminEv?.materials?.length === 1 && adminEv?.bankAccounts?.length === 1, adminEv);
r = await call('PUT', `/api/admin/events/${paidEv.ID}`, { cookie: admin, body: evBody({ status: 'published', speakers: [{ name: 'C' }], materials: [], bank_account_ids: [] }) });
check('ubah event: terbitkan', r.status === 200, r.data);
r = await call('GET', `/api/events/slug/${paidEv.slug}`);
check('ubah event: pemateri & materi diganti, tampil publik', r.status === 200 && r.data.data.speakers.length === 1 && r.data.data.speakers[0].name === 'C' && (r.data.data.materials || []).length === 0, r.data?.data?.speakers);
const reg1 = await call('POST', `/api/events/${paidEv.ID}/register`, { cookie: user, body: { name: 'Pengguna Uji', email: email.toUpperCase(), tier: 'premium', total_amount: 1, payment_proof: '/uploads/bukti.png' } });
check('daftar premium: biaya dihitung server (bukan dari isian)', reg1.status === 200 && reg1.data.data?.totalAmount === 75000 && reg1.data.status === 'waiting', reg1.data);
check('daftar dua kali dengan email sama ditolak', (await call('POST', `/api/events/${paidEv.ID}/register`, { body: { name: 'Lagi', email, tier: 'free' } })).status === 409);
check('daftar: email tidak valid ditolak', (await call('POST', `/api/events/${paidEv.ID}/register`, { body: { name: 'Orang', email: 'bukan-email' } })).status === 400);
check('daftar: bukti javascript: ditolak', (await call('POST', `/api/events/${paidEv.ID}/register`, { body: { name: 'Orang', email: `o${run}@contoh.id`, payment_proof: 'javascript:alert(1)' } })).status === 400);
const reg2 = await call('POST', `/api/events/${paidEv.ID}/register`, { body: { name: 'Tamu', email: `tamu${run}@contoh.id`, tier: 'premium' } });
check('daftar tanpa bukti bayar → belum unggah bukti', reg2.data.status === 'pending' && reg2.data.data?.totalAmount === 75000, reg2.data);
check('status pendaftaran tidak dikenal ditolak', (await call('PUT', `/api/admin/registrations/${reg1.data.data?.ID}/status`, { cookie: admin, body: { status: 'lunas' } })).status === 400);
check('verifikasi pendaftaran', (await call('PUT', `/api/admin/registrations/${reg1.data.data?.ID}/status`, { cookie: admin, body: { status: 'verified' } })).status === 200);
r = await call('GET', `/api/admin/registrations?event_id=${paidEv.ID}&status=verified`, { cookie: admin });
check('filter pendaftaran per event & status', r.data.data?.length === 1 && r.data.data[0].ticketCode === reg1.data.ticket_code, r.data);
check('peserta mendapat pemberitahuan verifikasi', (await call('GET', '/api/user/notifications', { cookie: user })).data.some((n) => n.message.includes(reg1.data.ticket_code)));
r = await call('GET', '/api/user/tickets', { cookie: user });
check('tiket terverifikasi muncul di Tiket Saya', r.data.data?.some((t) => t.ticketCode === reg1.data.ticket_code && t.status === 'verified'), r.data);
check('rekening nonaktif tidak tampil publik', (await call('GET', '/api/bank-accounts')).data.data.every((b) => b.isActive));
check('hapus rekening', (await call('DELETE', `/api/admin/bank-accounts/${bank.data.data?.ID}`, { cookie: admin })).status === 200);
check('hapus event berbayar', (await call('DELETE', `/api/admin/events/${paidEv.ID}`, { cookie: admin })).status === 200);
check('event terhapus hilang dari publik', (await call('GET', `/api/events/slug/${paidEv.slug}`)).status === 404);

// ---------- pengaturan situs ----------
check('pengaturan publik', (await call('GET', '/api/settings')).status === 200);
check('pengaturan: tanpa login ditolak', (await call('PUT', '/api/admin/settings', { body: { contact_email: 'a@b.co' } })).status === 401);
check('pengaturan: pengguna biasa ditolak', (await call('PUT', '/api/admin/settings', { cookie: user, body: { contact_email: 'a@b.co' } })).status === 403);
check('pengaturan: kunci tak dikenal ditolak', (await call('PUT', '/api/admin/settings', { cookie: admin, body: { jwt_secret: 'x' } })).status === 400);
check('pengaturan: tautan bukan https ditolak', (await call('PUT', '/api/admin/settings', { cookie: admin, body: { facebook_url: 'javascript:alert(1)' } })).status === 400);
check('pengaturan: email salah ditolak', (await call('PUT', '/api/admin/settings', { cookie: admin, body: { contact_email: 'bukan' } })).status === 400);
r = await call('PUT', '/api/admin/settings', { cookie: admin, body: { site_description: `Deskripsi ${run}`, contact_email: 'redaksi@contoh.id', instagram_url: 'https://instagram.com/uji' } });
check('pengaturan: simpan', r.status === 200 && r.data.site_description === `Deskripsi ${run}`, r.data);
r = await call('PUT', '/api/admin/settings', { cookie: admin, body: { instagram_url: '' } });
check('pengaturan: ubah sebagian, lainnya tetap', r.data.instagram_url === '' && r.data.contact_email === 'redaksi@contoh.id', r.data);

// ---------- halaman informasi ----------
r = await call('GET', '/api/pages/slug/kebijakan-privasi');
check('halaman: Kebijakan Privasi tersedia (dibuat otomatis sekali)', r.status === 200 && r.data.isPublished && r.data.content.includes('localStorage') && r.data.content.includes('## '), r.status);
const pg = await call('POST', '/api/admin/pages', { cookie: admin, body: { title: `Tentang Kami ${run}`, content: 'Isi halaman', menuOrder: 1, isPublished: false } });
check('halaman: buat (draft)', pg.status === 201 && pg.data.slug === `tentang-kami-${run}`, pg.data);
check('halaman draft tidak publik', (await call('GET', `/api/pages/slug/${pg.data.slug}`)).status === 404 && !(await call('GET', '/api/pages')).data.some((p) => p.ID === pg.data.ID));
check('halaman: slug ganda ditolak', (await call('POST', '/api/admin/pages', { cookie: admin, body: { title: `Tentang Kami ${run}` } })).status === 400);
check('halaman: terbitkan', (await call('PUT', `/api/admin/pages/${pg.data.ID}`, { cookie: admin, body: { title: `Tentang Kami ${run}`, slug: pg.data.slug, content: 'Isi baru', menuOrder: 2, isPublished: true } })).status === 200);
r = await call('GET', `/api/pages/slug/${pg.data.slug}`);
check('halaman terbit tampil publik', r.status === 200 && r.data.content === 'Isi baru' && (await call('GET', '/api/pages')).data.some((p) => p.ID === pg.data.ID && p.menuOrder === 2), r.data);
check('daftar halaman publik tanpa isi', (await call('GET', '/api/pages')).data.every((p) => !p.content));
check('halaman: pengguna biasa tidak bisa membuat', (await call('POST', '/api/admin/pages', { cookie: user, body: { title: 'X' } })).status === 403);
check('hapus halaman', (await call('DELETE', `/api/admin/pages/${pg.data.ID}`, { cookie: admin })).status === 200 && (await call('GET', `/api/pages/slug/${pg.data.slug}`)).status === 404);
check('halaman: slug yang dihapus bisa dipakai lagi', (await call('POST', '/api/admin/pages', { cookie: admin, body: { title: `Tentang Kami ${run}`, isPublished: false } })).status === 201);

// ---------- poster per posisi ----------
const pos = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Poster Tengah', image_url: up.data.url, target_url: '/event', placement: 'tengah' } });
check('poster: posisi tengah', pos.status === 201 && pos.data.placement === 'tengah', pos.data);
check('poster: posisi bawaan kanan', (await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Bawaan', image_url: up.data.url, is_active: false } })).data.placement === 'kanan');
check('poster: posisi tak dikenal ditolak', (await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'X', image_url: up.data.url, placement: 'atas' } })).status === 400);
check('poster: tautan javascript: ditolak', (await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'X', image_url: up.data.url, target_url: 'javascript:alert(1)' } })).status === 400);
r = await call('PUT', `/api/admin/banners/${pos.data.id}`, { cookie: admin, body: { title: 'Poster Header', image_url: up.data.url, target_url: 'https://contoh.id', placement: 'header', is_active: true } });
check('poster: ubah posisi & judul', r.status === 200 && r.data.placement === 'header' && r.data.title === 'Poster Header', r.data);
check('poster tampil publik dengan posisinya', (await call('GET', '/api/banners')).data.some((b) => b.id === pos.data.id && b.placement === 'header'));
check('hapus poster posisi', (await call('DELETE', `/api/admin/banners/${pos.data.id}`, { cookie: admin })).status === 200);

// header dengan gambar versi HP & carousel
const hdr = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Header HP', image_url: up.data.url, image_mobile_url: up.data.url, target_url: 'https://contoh.id', placement: 'header' } });
check('poster header: gambar versi HP tersimpan', hdr.status === 201 && hdr.data.image_mobile_url === up.data.url, hdr.data);
r = await call('PUT', `/api/admin/banners/${hdr.data.id}`, { cookie: admin, body: { title: 'Header HP', image_url: up.data.url, target_url: 'https://contoh.id', placement: 'header', is_active: true } });
check('poster header: ganti posisi tanpa kirim gambar HP tidak menghapusnya', r.status === 200 && r.data.image_mobile_url === up.data.url, r.data);
r = await call('PUT', `/api/admin/banners/${hdr.data.id}`, { cookie: admin, body: { title: 'Header HP', image_url: up.data.url, image_mobile_url: '', placement: 'header' } });
check('poster header: gambar HP bisa dikosongkan', r.status === 200 && r.data.image_mobile_url === '', r.data);
check('poster header: gambar HP javascript: ditolak', (await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'X', image_url: up.data.url, image_mobile_url: 'javascript:alert(1)', placement: 'header' } })).status === 400);
const slides = [];
for (let n = 1; n <= 3; n++) slides.push((await call('POST', '/api/admin/banners', { cookie: admin, body: { title: `Carousel ${n}`, image_url: up.data.url, placement: 'carousel' } })).data);
check('poster carousel: posisi diterima', slides.every((b) => b.placement === 'carousel' && b.id > 0), slides);
const inContent = await call('POST', '/api/admin/banners', { cookie: admin, body: { title: 'Iklan Konten', image_url: up.data.url, image_mobile_url: up.data.url, placement: 'konten' } });
check('poster: posisi di dalam isi berita diterima', inContent.status === 201 && inContent.data.placement === 'konten' && inContent.data.image_mobile_url === up.data.url, inContent.data);
slides.push(inContent.data);
r = await call('GET', '/api/banners');
check('poster carousel, isi berita & header tampil publik', slides.every((b) => r.data.some((x) => x.id === b.id && x.placement === b.placement)) && r.data.some((x) => x.id === hdr.data.id && x.placement === 'header'));
for (const b of [hdr.data, ...slides]) await call('DELETE', `/api/admin/banners/${b.id}`, { cookie: admin });
check('poster carousel & header terhapus', !(await call('GET', '/api/banners')).data.some((x) => [hdr.data.id, ...slides.map((b) => b.id)].includes(x.id)));

// ---------- kategori: menu, topik, induk ----------
const top = await call('POST', '/api/categories', { cookie: admin, body: { name: `Induk ${run}`, menuOrder: 9, isTopic: true } });
check('kategori: menu & topik', top.status === 200 && top.data.menuOrder === 9 && top.data.isTopic === true, top.data);
const child = await call('POST', '/api/categories', { cookie: admin, body: { name: `Anak ${run}`, parentId: top.data.ID } });
check('kategori: sub-kategori', child.status === 200 && child.data.parentId === top.data.ID, child.data);
check('kategori: induk dirinya sendiri ditolak', (await call('PUT', `/api/categories/${top.data.ID}`, { cookie: admin, body: { name: `Induk ${run}`, parentId: top.data.ID } })).status === 400);
check('kategori: induk = turunannya ditolak', (await call('PUT', `/api/categories/${top.data.ID}`, { cookie: admin, body: { name: `Induk ${run}`, parentId: child.data.ID } })).status === 400);
check('kategori: nama ganda ditolak', (await call('POST', '/api/categories', { cookie: admin, body: { name: `Induk ${run}` } })).status === 400);
r = await call('PUT', `/api/categories/${top.data.ID}`, { cookie: admin, body: { name: `Induk ${run}`, menuOrder: 0, isTopic: false } });
check('kategori: keluarkan dari menu', r.status === 200 && r.data.menuOrder === 0 && r.data.isTopic === false, r.data);
check('hapus induk: anak naik jadi kategori utama', (await call('DELETE', `/api/categories/${top.data.ID}`, { cookie: admin })).status === 200 && (await call('GET', '/api/categories')).data.find((c) => c.ID === child.data.ID)?.parentId === null);
check('kategori terhapus: namanya bisa dipakai lagi', (await call('POST', '/api/categories', { cookie: admin, body: { name: `Induk ${run}` } })).status === 200);

// ---------- tim redaksi: akun, hak akses, riwayat ----------
for (const [m, p] of [['GET', '/api/admin/users'], ['POST', '/api/admin/users'], ['GET', '/api/admin/activity'], ['GET', '/api/admin/videos'], ['POST', '/api/admin/videos']]) {
  check(`${m} ${p}: pembaca 403`, (await call(m, p, { cookie: user, body: m === 'POST' ? {} : undefined })).status === 403);
}
const staffAccount = async (name, role) => {
  const mail = `${role}-${name.toLowerCase().replace(/\W+/g, '')}-${run}@contoh.id`;
  const res = await call('POST', '/api/admin/users', { cookie: admin, body: { name: `${name} ${run}`, email: mail, password: 'rahasia-redaksi', role } });
  const session = cookieOf(await call('POST', '/api/auth/login', { body: { email: mail, password: 'rahasia-redaksi' } }));
  return { id: res.data.id, name: `${name} ${run}`, email: mail, status: res.status, role: res.data.role, cookie: session };
};
const penA = await staffAccount('Penulis A', 'penulis');
const penB = await staffAccount('Penulis B', 'penulis');
const edt = await staffAccount('Editor', 'editor');
check('admin: tambah akun penulis', penA.status === 201 && penA.role === 'penulis' && penA.cookie.startsWith('auth_token='), penA);
check('admin: tambah akun editor', edt.status === 201 && edt.role === 'editor' && edt.cookie.startsWith('auth_token='), edt);
check('akun: email ganda ditolak', (await call('POST', '/api/admin/users', { cookie: admin, body: { name: 'Ganda', email: penA.email, password: 'rahasia-redaksi', role: 'penulis' } })).status === 409);
check('akun: password pendek ditolak', (await call('POST', '/api/admin/users', { cookie: admin, body: { name: 'Pendek', email: `p-${run}@contoh.id`, password: '123', role: 'penulis' } })).status === 400);
check('akun: peran tak dikenal ditolak', (await call('POST', '/api/admin/users', { cookie: admin, body: { name: 'Raja', email: `r-${run}@contoh.id`, password: 'rahasia-redaksi', role: 'superadmin' } })).status === 400);
check('akun: profil penulis berperan penulis', (await call('GET', '/api/auth/profile', { cookie: penA.cookie })).data.role === 'penulis');
for (const [m, p] of [['GET', '/api/admin/users'], ['GET', '/api/admin/videos'], ['POST', '/api/categories'], ['GET', '/api/admin/banners'], ['PUT', '/api/admin/settings']]) {
  check(`${m} ${p}: penulis 403`, (await call(m, p, { cookie: penA.cookie, body: m !== 'GET' ? {} : undefined })).status === 403);
}
check('akun: editor tidak bisa kelola akun', (await call('GET', '/api/admin/users', { cookie: edt.cookie })).status === 403);
r = await call('GET', '/api/admin/users?role=staff', { cookie: admin });
check('akun: daftar tim redaksi', r.status === 200 && r.data.some((u) => u.id === penA.id && u.role === 'penulis') && !r.data.some((u) => u.email === email), r.data?.length);

// Penulis menulis berita
const penNews = await call('POST', '/api/news', { cookie: penA.cookie, body: { title: `Tulisan Penulis ${run}`, content: '<p>Isi tulisan penulis.</p>', category: catName, status: 'published', author: 'Nama Orang Lain', isFeatured: true } });
const pn = penNews.data.data || {};
check('penulis: buat berita', penNews.status === 201 && pn.ID > 0, penNews.data);
check('penulis: nama di berita = nama akunnya', pn.author === penA.name && pn.createdByName === penA.name && pn.author_id === penA.id, pn);
check('penulis: tidak bisa menandai unggulan', pn.isFeatured === false);
const penDraft = (await call('POST', '/api/news', { cookie: penA.cookie, body: { title: `Draf Penulis ${run}`, content: '<p>Draf.</p>', status: 'draft' } })).data.data || {};
check('penulis: draf sendiri terlihat', (await call('GET', `/api/news/${penDraft.ID}`, { cookie: penA.cookie })).status === 200);
check('penulis lain: draf orang lain tidak terlihat', (await call('GET', `/api/news/${penDraft.ID}`, { cookie: penB.cookie })).status === 404);
check('editor: draf penulis terlihat', (await call('GET', `/api/news/${penDraft.ID}`, { cookie: edt.cookie })).status === 200);
r = await call('GET', '/api/news?status=all&limit=100', { cookie: penB.cookie });
check('penulis lain: daftar dashboard hanya berita sendiri', r.status === 200 && !r.data.some((a) => a.ID === pn.ID || a.ID === penDraft.ID), r.data?.length);
r = await call('GET', '/api/news?status=all&limit=100', { cookie: penA.cookie });
check('penulis: daftar dashboard berisi tulisannya (termasuk draf)', r.data.some((a) => a.ID === penDraft.ID) && r.data.every((a) => a.author_id === penA.id));
check('penulis lain: ubah berita orang lain ditolak', (await call('PUT', `/api/news/${pn.ID}`, { cookie: penB.cookie, body: { title: 'Dibajak' } })).status === 403);
check('penulis lain: hapus berita orang lain ditolak', (await call('DELETE', `/api/news/${pn.ID}`, { cookie: penB.cookie })).status === 403);
check('berita tetap utuh setelah percobaan', (await call('GET', `/api/news/${pn.ID}`)).data.title === `Tulisan Penulis ${run}`);
r = await call('PUT', `/api/news/${pn.ID}`, { cookie: penA.cookie, body: { title: `Tulisan Penulis ${run} (revisi)`, author: 'Orang Lain', isTrending: true } });
check('penulis: ubah berita sendiri', r.status === 200 && r.data.data.title.endsWith('(revisi)') && r.data.data.author === penA.name && r.data.data.isTrending === false, r.data);
r = await call('PUT', `/api/news/${pn.ID}`, { cookie: edt.cookie, body: { title: `Tulisan Penulis ${run} (disunting editor)`, content: '<p>Isi disunting editor.</p>' } });
check('editor: ubah berita penulis', r.status === 200 && r.data.data.updatedByName === edt.name && r.data.data.author === penA.name, r.data);

const logsOf = async (cookie, id) => (await call('GET', `/api/admin/activity?type=berita&target_id=${id}&limit=50`, { cookie })).data || [];
let logs = await logsOf(admin, pn.ID);
check('riwayat: tercatat pembuatan oleh penulis', logs.some((l) => l.action === 'buat' && l.userId === penA.id && l.userRole === 'penulis'), logs);
check('riwayat: tercatat suntingan editor beserta kolomnya', logs.some((l) => l.action === 'ubah' && l.userId === edt.id && /judul/.test(l.detail) && /isi/.test(l.detail)), logs);
check('riwayat: percobaan yang ditolak tidak tercatat', !logs.some((l) => l.userId === penB.id));
const before = logs.length;
await call('PUT', `/api/news/${pn.ID}`, { cookie: edt.cookie, body: { title: `Tulisan Penulis ${run} (disunting editor)` } });
check('riwayat: simpan tanpa perubahan tidak dicatat', (await logsOf(admin, pn.ID)).length === before);
check('riwayat: penulis melihat suntingan orang lain pada tulisannya', (await logsOf(penA.cookie, pn.ID)).some((l) => l.userId === edt.id));
check('riwayat: penulis lain tidak melihatnya', (await logsOf(penB.cookie, pn.ID)).length === 0);
await call('PUT', `/api/news/${pn.ID}`, { cookie: edt.cookie, body: { status: 'draft' } });
check('riwayat: tarik jadi draf tercatat', (await logsOf(admin, pn.ID)).some((l) => l.action === 'tarik' && l.userId === edt.id));
await call('PUT', `/api/news/${pn.ID}`, { cookie: edt.cookie, body: { status: 'published' } });
check('riwayat: terbitkan tercatat', (await logsOf(admin, pn.ID)).some((l) => l.action === 'terbitkan'));
r = await call('GET', `/api/admin/activity?user_id=${edt.id}`, { cookie: admin });
check('riwayat: saring per orang + jumlah', r.status === 200 && r.data.every((l) => l.userId === edt.id) && Number(r.headers.get('x-total-count')) === r.data.length, r.data);
r = await call('GET', '/api/admin/stats', { cookie: penA.cookie });
check('ringkasan penulis: hanya beritanya', r.status === 200 && r.data.news.total === 2 && r.data.subscribers === 0, r.data);

// Admin mengatur akun
check('admin: tidak bisa ubah peran sendiri', (await call('PUT', `/api/admin/users/${me.data.id}`, { cookie: admin, body: { role: 'penulis' } })).status === 400);
check('admin: tidak bisa menonaktifkan diri', (await call('PUT', `/api/admin/users/${me.data.id}`, { cookie: admin, body: { suspended: true } })).status === 400);
r = await call('PUT', `/api/admin/users/${penB.id}`, { cookie: admin, body: { suspended: true } });
check('admin: nonaktifkan akun', r.status === 200 && r.data.suspended === true, r.data);
check('akun nonaktif: sesi lama langsung ditolak', (await call('GET', '/api/auth/profile', { cookie: penB.cookie })).status === 401);
check('akun nonaktif: sesi publik dianggap tamu', (await call('GET', '/api/auth/session', { cookie: penB.cookie })).data.loggedIn === false);
check('akun nonaktif: tidak bisa masuk', (await call('POST', '/api/auth/login', { body: { email: penB.email, password: 'rahasia-redaksi' } })).status === 403);
check('akun aktif lagi bisa masuk', (await call('PUT', `/api/admin/users/${penB.id}`, { cookie: admin, body: { suspended: false } })).status === 200 && (await call('POST', '/api/auth/login', { body: { email: penB.email, password: 'rahasia-redaksi' } })).status === 200);
check('admin: reset password', (await call('PUT', `/api/admin/users/${penB.id}`, { cookie: admin, body: { password: 'password-baru-1' } })).status === 200 && (await call('POST', '/api/auth/login', { body: { email: penB.email, password: 'password-baru-1' } })).status === 200);
check('admin: ubah peran berlaku seketika', (await call('PUT', `/api/admin/users/${penB.id}`, { cookie: admin, body: { role: 'user' } })).status === 200 && (await call('POST', '/api/news', { cookie: penB.cookie, body: { title: 'x', content: 'y' } })).status === 403);
r = await call('GET', `/api/admin/activity?type=pengguna&target_id=${penB.id}`, { cookie: admin });
check('riwayat: perubahan akun tercatat', r.data.some((l) => /dinonaktifkan/.test(l.detail)) && r.data.some((l) => /password direset/.test(l.detail)) && !r.data.some((l) => /password-baru/.test(l.detail)), r.data);

// ---------- video ----------
const yt = [['https://youtu.be/aqz-KE-bpKQ?si=abc', 'aqz-KE-bpKQ'], ['https://www.youtube.com/watch?v=jNQXAC9IVRw&t=10s', 'jNQXAC9IVRw'], ['https://youtube.com/shorts/aqz-KE-bpKQ', 'aqz-KE-bpKQ'], ['m.youtube.com/watch?v=jNQXAC9IVRw', 'jNQXAC9IVRw']];
const vids = [];
for (const [url, id] of yt) {
  const v = await call('POST', '/api/admin/videos', { cookie: edt.cookie, body: { title: `Video ${run} ${id}`, url, sortOrder: vids.length } });
  check(`video: alamat dikenali (${url})`, v.status === 201 && v.data.youtubeId === id, v.data);
  vids.push(v.data);
}
check('video: alamat bukan YouTube ditolak', (await call('POST', '/api/admin/videos', { cookie: edt.cookie, body: { title: 'X', url: 'https://vimeo.com/123' } })).status === 400);
check('video: judul kosong ditolak', (await call('POST', '/api/admin/videos', { cookie: edt.cookie, body: { title: ' ', url: yt[0][0] } })).status === 400);
r = await call('PUT', `/api/admin/videos/${vids[1].ID}`, { cookie: edt.cookie, body: { title: `Disembunyikan ${run}`, url: yt[1][0], isPublished: false } });
check('video: sembunyikan', r.status === 200 && r.data.isPublished === false, r.data);
r = await call('GET', '/api/videos');
check('video: publik hanya yang tampil, urut', r.data.some((v) => v.ID === vids[0].ID) && !r.data.some((v) => v.ID === vids[1].ID), r.data);
check('video: semua ada di dashboard', (await call('GET', '/api/admin/videos', { cookie: edt.cookie })).data.some((v) => v.ID === vids[1].ID));
r = await call('PUT', '/api/admin/settings', { cookie: admin, body: { video_section_title: 'EnhaPodcast', video_channel_url: 'https://www.youtube.com/@uji' } });
check('video: judul kolom & kanal tersimpan', r.status === 200 && r.data.video_section_title === 'EnhaPodcast' && r.data.video_channel_url === 'https://www.youtube.com/@uji', r.data);
check('video: tautan kanal bukan http ditolak', (await call('PUT', '/api/admin/settings', { cookie: admin, body: { video_channel_url: 'javascript:alert(1)' } })).status === 400);
for (const v of vids) check(`video: hapus #${v.ID}`, (await call('DELETE', `/api/admin/videos/${v.ID}`, { cookie: edt.cookie })).status === 200);
check('video: terhapus hilang dari publik', !(await call('GET', '/api/videos')).data.some((v) => vids.some((x) => x.ID === v.ID)));
check('riwayat: video tercatat', (await call('GET', `/api/admin/activity?type=video&user_id=${edt.id}`, { cookie: admin })).data.filter((l) => l.action === 'hapus').length === vids.length);
await call('PUT', '/api/admin/settings', { cookie: admin, body: { video_section_title: '', video_channel_url: '' } });

// Penulis menghapus tulisannya sendiri
check('penulis: hapus berita sendiri', (await call('DELETE', `/api/news/${penDraft.ID}`, { cookie: penA.cookie })).status === 200);
check('riwayat: penghapusan tercatat dengan judul', (await logsOf(admin, penDraft.ID)).some((l) => l.action === 'hapus' && l.targetTitle === `Draf Penulis ${run}` && l.userId === penA.id));
check('editor: hapus berita penulis', (await call('DELETE', `/api/news/${pn.ID}`, { cookie: edt.cookie })).status === 200);

// ---------- kontributor: tulisan baru terbit setelah disetujui editor ----------
const kon = await staffAccount('Kontributor', 'kontributor');
check('akun: tambah kontributor', kon.status === 201 && kon.role === 'kontributor' && kon.cookie.startsWith('auth_token='), kon);
check('kontributor: bisa masuk dashboard (profil)', (await call('GET', '/api/auth/profile', { cookie: kon.cookie })).data.role === 'kontributor');
r = await call('POST', '/api/news', { cookie: kon.cookie, body: { title: `Tulisan Kontributor ${run}`, content: '<p>Isi tulisan kontributor.</p>', category: catName, status: 'published', author: 'Orang Lain', isFeatured: true } });
const kn = r.data.data || {};
check('kontributor: minta terbit → menunggu persetujuan', r.status === 201 && kn.status === 'review' && kn.isPublished === false && kn.author === kon.name && kn.isFeatured === false, r.data);
check('kontributor: belum tampil di situs', (await call('GET', `/api/news/slug/${kn.slug}`)).status === 404);

// ---------- pendaftar baru = Pembaca; admin yang menaikkan jadi kontributor ----------
{
  const uid = reg.data.user.id;
  check('pembaca: tidak bisa menulis berita', (await call('POST', '/api/news', { cookie: user, body: { title: `Pembaca ${run}`, content: '<p>x</p>', category: catName } })).status === 403);
  const listed = (await call('GET', `/api/admin/users?role=user&q=${encodeURIComponent(email)}`, { cookie: admin })).data;
  check('pembaca: terlihat di Akun Redaksi (filter Pembaca)', Array.isArray(listed) && listed.some((u) => u.id === uid && u.role === 'user'), listed);
  r = await call('PUT', `/api/admin/users/${uid}`, { cookie: admin, body: { role: 'kontributor' } });
  check('admin: ubah pembaca jadi kontributor', r.status === 200 && r.data.role === 'kontributor', r.data);
  r = await call('POST', '/api/news', { cookie: user, body: { title: `Dari Pembaca ${run}`, content: '<p>Isi.</p>', category: catName, status: 'published' } });
  check('pembaca yang dinaikkan: tulisan menunggu persetujuan editor', r.status === 201 && (r.data.data || r.data).status === 'review', r.data);
  const nid = (r.data.data || r.data).ID;
  if (nid) await call('DELETE', `/api/news/${nid}`, { cookie: admin });
  r = await call('PUT', `/api/admin/users/${uid}`, { cookie: admin, body: { role: 'user' } });
  check('admin: kembalikan jadi pembaca', r.status === 200 && r.data.role === 'user', r.data);
}

// ---------- admin menghapus akun ----------
{
  const target = await staffAccount('Akan Dihapus', 'penulis');
  r = await call('POST', '/api/news', { cookie: target.cookie, body: { title: `Berita Akun Dihapus ${run}`, content: '<p>Isi tetap ada.</p>', category: catName, status: 'published' } });
  const tn = r.data.data || {};
  check('hapus akun: penulis tidak boleh menghapus akun', (await call('DELETE', `/api/admin/users/${target.id}`, { cookie: penA.cookie })).status === 403);
  check('hapus akun: tanpa masuk ditolak', (await call('DELETE', `/api/admin/users/${target.id}`)).status === 401);
  const adminId = (await call('GET', '/api/auth/session', { cookie: admin })).data.user.id;
  r = await call('DELETE', `/api/admin/users/${adminId}`, { cookie: admin });
  check('hapus akun: admin tidak bisa menghapus akun sendiri', r.status === 400, r.data);
  check('hapus akun: akun tak ada → 404', (await call('DELETE', '/api/admin/users/999999999', { cookie: admin })).status === 404);
  r = await call('DELETE', `/api/admin/users/${target.id}`, { cookie: admin });
  check('hapus akun: admin menghapus akun', r.status === 200, r.data);
  check('hapus akun: sesi akun terhapus langsung tidak berlaku', (await call('GET', '/api/auth/profile', { cookie: target.cookie })).status === 401);
  check('hapus akun: sesi publik jadi tamu', (await call('GET', '/api/auth/session', { cookie: target.cookie })).data.loggedIn === false);
  check('hapus akun: tidak bisa masuk lagi', (await call('POST', '/api/auth/login', { body: { email: target.email, password: 'rahasia-redaksi' } })).status === 401);
  check('hapus akun: hilang dari Akun Redaksi', ((await call('GET', `/api/admin/users?id=${target.id}`, { cookie: admin })).data || []).length === 0);
  r = await call('GET', `/api/news/slug/${tn.slug}`);
  check('hapus akun: berita tulisannya tetap tampil', r.status === 200 && (r.data.data || r.data).author === target.name, r.data);
  check('riwayat: penghapusan akun tercatat', ((await call('GET', `/api/admin/activity?type=pengguna&target_id=${target.id}`, { cookie: admin })).data || []).some((l) => l.action === 'hapus'));
  r = await call('POST', '/api/admin/users', { cookie: admin, body: { name: 'Daftar Ulang', email: target.email, password: 'rahasia-redaksi', role: 'user' } });
  check('hapus akun: email bisa dipakai lagi', r.status === 201, r.data);
  if (r.data.id) await call('DELETE', `/api/admin/users/${r.data.id}`, { cookie: admin });
  if (tn.ID) await call('DELETE', `/api/news/${tn.ID}`, { cookie: admin });
}

// ---------- algoritma: pencarian BM25, asisten penulisan, Naive Bayes komentar ----------
{
  // kata unik (huruf saja) per uji, agar hasil tidak tercampur data uji sebelumnya
  const uniq = 'zr' + [...String(run)].map((d) => 'abcdefghij'[d]).join('');
  const body = `<p>Dinas pendidikan menggelar pelatihan robotika ${uniq} untuk guru sekolah dasar di Purbalingga. Pelatihan berlangsung tiga hari di aula kabupaten.</p>` +
    `<p>Peserta pelatihan ${uniq} belajar merakit robot sederhana dan menyusun materi pembelajaran. Cuaca hari itu cerah.</p>` +
    `<p>Kepala dinas berharap pelatihan robotika ${uniq} meningkatkan kualitas pembelajaran sains di sekolah.</p>`;
  r = await call('POST', '/api/news', { cookie: penA.cookie, body: { title: `Pelatihan Robotika ${uniq} untuk Guru`, content: body, category: catName, tags: `robotika, ${uniq}`, status: 'published' } });
  const ai = r.data.data || {};
  check('algoritma: berita uji terbit', r.status === 201 && ai.status === 'published', r.data);
  // sebelum indeks diperbarui pun berita baru sudah bisa dicari (dicocokkan langsung)
  r = await call('GET', `/api/news?q=${uniq}&lite=1`);
  check('cari: berita baru langsung bisa dicari', r.headers.get('x-search-engine') === 'bm25' && r.data.some?.((a) => a.ID === ai.ID), r.data);
  // indeks pencarian dibangun ulang di latar belakang (paling cepat tiap 10 detik);
  // "melatih" hanya cocok lewat stemming (pelatihan → latih), jadi ini menunggu indeks BM25
  let found = false;
  for (let i = 0; i < 40 && !found; i++) {
    r = await call('GET', `/api/news?q=${encodeURIComponent(`melatih ${uniq}`)}&lite=1`);
    found = r.headers.get('x-search-engine') === 'bm25' && r.data.some?.((a) => a.ID === ai.ID);
    if (!found) await new Promise((res) => setTimeout(res, 1000));
  }
  check('cari: berita baru masuk indeks BM25; stemming ("melatih" menemukan "pelatihan")', found, r.data);
  const typo = uniq.slice(0, 4) + uniq.slice(5); // satu huruf hilang
  r = await call('GET', `/api/news?q=${typo}&lite=1`);
  check('cari: salah ketik dikoreksi otomatis', decodeURIComponent(r.headers.get('x-search-corrected') || '') === uniq && r.data.some?.((a) => a.ID === ai.ID), [typo, r.headers.get('x-search-corrected')]);
  r = await call('GET', `/api/news?q=${uniq}&tag=tidak-ada-${run}&lite=1`);
  check('cari: filter tag tetap berlaku', r.status === 200 && r.data.length === 0 && r.headers.get('x-total-count') === '0', r.data);
  r = await call('GET', `/api/news?q=${uniq}&status=all`, { cookie: admin });
  check('cari staf (draf ikut) tetap pencocokan teks', r.status === 200 && !r.headers.get('x-search-engine') && r.data.some((a) => a.ID === ai.ID));

  // Saran pencarian saat mengetik
  r = await call('GET', `/api/search/suggest?q=robotika%20${uniq.slice(0, 6)}`);
  check('saran cari: melengkapi kata dari judul + berita teratas', r.status === 200 && r.data.queries?.some((s) => s.text === `robotika ${uniq}` && s.count >= 1) && r.data.articles?.some((a) => a.id === ai.ID && a.slug && !a.content), r.data);
  r = await call('GET', `/api/search/suggest?q=${typo}`);
  check('saran cari: salah ketik → "Maksud Anda"', r.status === 200 && r.data.corrected === uniq && r.data.queries?.some((s) => s.text === uniq), r.data);
  r = await call('GET', '/api/search/suggest?q=r');
  check('saran cari: satu huruf → kosong', r.status === 200 && r.data.queries.length === 0 && r.data.articles.length === 0, r.data);
  r = await call('GET', `/api/search/suggest?q=${encodeURIComponent('x'.repeat(500))}`);
  check('saran cari: ketikan sangat panjang tetap aman', r.status === 200 && Array.isArray(r.data.queries), r.status);

  // Asisten penulisan
  check('asisten: tanpa masuk ditolak', (await call('POST', '/api/news/assist', { body: { title: 'x', content: 'y' } })).status === 401);
  check('asisten: pembaca ditolak', (await call('POST', '/api/news/assist', { cookie: user, body: { title: 'x', content: 'y' } })).status === 403);
  r = await call('POST', '/api/news/assist', { cookie: penA.cookie, body: { title: `Pelatihan Robotika ${uniq} untuk Guru`, content: body, tags: '' } });
  const asst = r.data || {};
  check('asisten: ringkasan TextRank dari kalimat isi (tanpa kalimat cuaca)', r.status === 200 && asst.summary.includes(uniq) && !asst.summary.includes('Cuaca') && asst.summary.length <= 260, asst.summary);
  check('asisten: saran kategori (Naive Bayes) dari kategori yang ada', Array.isArray(asst.categories) && asst.categories.length >= 1 && asst.categories.every((c) => typeof c.name === 'string' && c.prob >= 0 && c.prob <= 1), asst.categories);
  check('asisten: berita ganda terdeteksi (cosine)', asst.duplicates?.some((d) => d.id === ai.ID && d.similarity >= 0.6), asst.duplicates);
  check('asisten: saran tag dari berita mirip (k-NN)', asst.tags?.some((t) => t.tag.toLowerCase() === uniq), asst.tags);
  r = await call('POST', '/api/news/assist', { cookie: penA.cookie, body: { title: `Pelatihan Robotika ${uniq} untuk Guru`, content: body, tags: uniq, excludeId: ai.ID } });
  check('asisten: berita yang sedang diubah tidak dianggap ganda; tag yang sudah ada tidak disarankan', !r.data.duplicates?.some((d) => d.id === ai.ID) && !r.data.tags?.some((t) => t.tag.toLowerCase() === uniq), r.data);
  const rd = asst.readability;
  check('asisten: skor keterbacaan + level', rd && rd.score >= 0 && rd.score <= 100 && ['mudah', 'sedang', 'sulit'].includes(rd.level) && rd.words > 30 && rd.paragraphs >= 1 && Array.isArray(rd.tips) && Array.isArray(rd.longest), rd);
  const fc = asst.forecast;
  check('asisten: perkiraan pembaca 7 hari pertama', fc && ['mirip', 'situs', 'kosong'].includes(fc.basis) && fc.days === 7 && (fc.basis === 'kosong' || (fc.low <= fc.median && fc.median <= fc.high)), fc);
  r = await call('POST', '/api/news/assist', { cookie: penA.cookie, body: { title: '', content: '' } });
  check('asisten: naskah kosong → tanpa saran', r.status === 200 && r.data.summary === '' && r.data.categories.length === 0 && !r.data.readability && !r.data.forecast);

  // Ringkasan buatan penulis tersimpan
  r = await call('PUT', `/api/news/${ai.ID}`, { cookie: penA.cookie, body: { title: `Pelatihan Robotika ${uniq} untuk Guru`, content: body, category: catName, tags: `robotika, ${uniq}`, status: 'published', excerpt: asst.summary } });
  check('asisten: ringkasan otomatis tersimpan sebagai ringkasan berita', r.status === 200 && r.data.data?.excerpt === asst.summary, r.data.data?.excerpt);

  // Naive Bayes komentar + koreksi admin
  r = await call('POST', '/api/comments', { cookie: user, body: { news_id: ai.ID, content: 'Terima kasih, pelatihannya sangat bermanfaat' } });
  const ncm = r.data.data || {};
  const aiComments = [ncm.ID];
  check('sentimen (Naive Bayes): komentar positif', r.status === 201 && ncm.sentiment === 'positive' && ncm.sentiment_score > 0, ncm);
  r = await call('POST', '/api/comments', { cookie: user, body: { news_id: ai.ID, content: 'Kapan pendaftaran pelatihannya dibuka?' } });
  check('sentimen: pertanyaan → netral', r.data.data?.sentiment === 'neutral', r.data.data);
  aiComments.push(r.data.data?.ID);
  r = await call('POST', '/api/comments', { cookie: user, body: { news_id: ai.ID, content: 'Pelatihannya tidak bermanfaat dan mengecewakan' } });
  check('sentimen: negasi & kata negatif → negatif', r.data.data?.sentiment === 'negative', r.data.data);
  aiComments.push(r.data.data?.ID);
  check('label komentar: hanya admin', (await call('PUT', `/api/admin/comments/${ncm.ID}/label`, { cookie: penA.cookie, body: { label: 'negative' } })).status === 403);
  check('label komentar: label tak dikenal ditolak', (await call('PUT', `/api/admin/comments/${ncm.ID}/label`, { cookie: admin, body: { label: 'marah' } })).status === 400);
  const before = (await call('GET', '/api/admin/ai', { cookie: admin })).data.sentiment?.admin ?? -1;
  r = await call('PUT', `/api/admin/comments/${ncm.ID}/label`, { cookie: admin, body: { label: 'neutral' } });
  check('label komentar: koreksi admin tersimpan', r.status === 200 && r.data.sentiment === 'neutral' && r.data.sentiment_label === 'neutral', r.data);
  const st = (await call('GET', '/api/admin/ai', { cookie: admin })).data;
  check('label komentar: koreksi menjadi data latih (model dilatih ulang)', st.sentiment?.admin === before + 1, [before, st.sentiment?.admin]);
  check('komentar: label koreksi terlihat admin', (await call('GET', '/api/comments', { cookie: admin })).data.some((x) => x.ID === ncm.ID && x.sentiment_label === 'neutral' && x.sentiment === 'neutral'));
  r = await call('PUT', `/api/admin/comments/${ncm.ID}/label`, { cookie: admin, body: { label: '' } });
  check('label komentar: batalkan koreksi → dinilai ulang model', r.status === 200 && r.data.sentiment === 'positive' && r.data.sentiment_label === '', r.data);
  r = await call('POST', '/api/admin/comments/reanalyze', { cookie: admin });
  check('analisis ulang semua komentar', r.status === 200 && r.data.total >= 3 && r.data.changed >= 0, r.data);
  check('analisis ulang: hanya admin', (await call('POST', '/api/admin/comments/reanalyze', { cookie: penA.cookie })).status === 403);

  // Halaman Algoritma
  check('algoritma: ringkasan hanya admin', (await call('GET', '/api/admin/ai', { cookie: penA.cookie })).status === 403);
  check('algoritma: status lengkap', !!st.search?.docs && !!st.recommend && st.sentiment?.evaluation?.accuracy > 0 && st.sentiment?.lexicon && Array.isArray(st.banners), Object.keys(st));
  r = await call('POST', '/api/admin/ai/sentiment', { cookie: admin, body: { text: 'Programnya bagus sekali, terima kasih' } });
  check('algoritma: coba sentimen', r.status === 200 && r.data.final.sentiment === 'positive' && r.data.naiveBayes.length === 3 && Math.abs(r.data.naiveBayes.reduce((a, p) => a + p.prob, 0) - 1) < 1e-6, r.data);
  check('algoritma: coba sentimen kosong ditolak', (await call('POST', '/api/admin/ai/sentiment', { cookie: admin, body: { text: ' ' } })).status === 400);
  // bersihkan: komentar uji tidak boleh tertinggal di Analisis Komentar (uji browser memakai teks serupa)
  for (const id of aiComments.filter(Boolean)) await call('DELETE', `/api/comments/${id}`, { cookie: admin });
  await call('DELETE', `/api/news/${ai.ID}`, { cookie: admin });
}
check('kontributor: terlihat di dashboard sendiri', (await call('GET', '/api/news?status=review&limit=100', { cookie: kon.cookie })).data.some((a) => a.ID === kn.ID));
check('editor: daftar menunggu persetujuan', (await call('GET', '/api/news?status=review&limit=100', { cookie: edt.cookie })).data.some((a) => a.ID === kn.ID));
check('ringkasan: jumlah menunggu persetujuan', (await call('GET', '/api/admin/stats', { cookie: admin })).data.news.review >= 1);
check('kontributor: tidak bisa menyetujui sendiri', (await call('POST', `/api/news/${kn.ID}/review`, { cookie: kon.cookie, body: { keputusan: 'setujui' } })).status === 403);
check('penulis: tidak bisa menyetujui', (await call('POST', `/api/news/${kn.ID}/review`, { cookie: penA.cookie, body: { keputusan: 'setujui' } })).status === 403);
check('editor: tolak tanpa catatan ditolak', (await call('POST', `/api/news/${kn.ID}/review`, { cookie: edt.cookie, body: { keputusan: 'tolak' } })).status === 400);
check('editor: keputusan tak dikenal ditolak', (await call('POST', `/api/news/${kn.ID}/review`, { cookie: edt.cookie, body: { keputusan: 'mungkin' } })).status === 400);
r = await call('POST', `/api/news/${kn.ID}/review`, { cookie: edt.cookie, body: { keputusan: 'tolak', catatan: 'Tambahkan sumber dan foto.' } });
check('editor: kembalikan dengan catatan', r.status === 200 && r.data.data.status === 'draft' && r.data.data.reviewNote === 'Tambahkan sumber dan foto.', r.data);
r = await call('PUT', `/api/news/${kn.ID}`, { cookie: kon.cookie, body: { content: '<p>Isi diperbaiki, dengan sumber.</p>', status: 'published' } });
check('kontributor: perbaiki & kirim ulang → menunggu, catatan hilang', r.status === 200 && r.data.data.status === 'review' && r.data.data.reviewNote === '' && r.data.data.isPublished === false, r.data);
r = await call('POST', `/api/news/${kn.ID}/review`, { cookie: edt.cookie, body: { keputusan: 'setujui' } });
check('editor: setujui → terbit', r.status === 200 && r.data.data.status === 'published' && r.data.data.isPublished === true && r.data.data.updatedByName === edt.name, r.data);
check('setelah disetujui: tampil di situs', (await call('GET', `/api/news/slug/${kn.slug}`)).status === 200);
check('setujui lagi ditolak (sudah terbit)', (await call('POST', `/api/news/${kn.ID}/review`, { cookie: edt.cookie, body: { keputusan: 'setujui' } })).status === 400);
r = await call('PUT', `/api/news/${kn.ID}`, { cookie: kon.cookie, body: { title: 'Diubah setelah terbit' } });
check('kontributor: tidak bisa mengubah setelah terbit', r.status === 403 && /disetujui/.test(r.data.error), r.data);
check('kontributor: tidak bisa menghapus setelah terbit', (await call('DELETE', `/api/news/${kn.ID}`, { cookie: kon.cookie })).status === 403);
logs = await logsOf(admin, kn.ID);
check('riwayat: kirim, tolak (dengan catatan), kirim ulang, setujui', ['buat', 'tolak', 'kirim', 'setujui'].every((a) => logs.some((l) => l.action === a)) && logs.some((l) => l.action === 'tolak' && l.detail === 'Tambahkan sumber dan foto.'), logs.map((l) => l.action));
check('riwayat: kontributor melihat keputusan editor pada tulisannya', (await logsOf(kon.cookie, kn.ID)).some((l) => l.action === 'setujui' && l.userId === edt.id));
const konDraft = (await call('POST', '/api/news', { cookie: kon.cookie, body: { title: `Draf Kontributor ${run}`, content: '<p>Draf.</p>', status: 'draft' } })).data.data || {};
check('kontributor: simpan draf', konDraft.status === 'draft');
check('kontributor: hapus draf sendiri', (await call('DELETE', `/api/news/${konDraft.ID}`, { cookie: kon.cookie })).status === 200);
check('editor: hapus tulisan kontributor', (await call('DELETE', `/api/news/${kn.ID}`, { cookie: edt.cookie })).status === 200);
check('versi: penulis tidak bisa melihat versi berita orang lain', (await call('GET', `/api/news/${rv.ID}/revisions`, { cookie: penA.cookie })).status === 403);
check('versi: penulis tidak bisa mengembalikan versi berita orang lain', (await call('POST', `/api/news/${rv.ID}/revisions/${revs[2].id}/restore`, { cookie: penA.cookie })).status === 403);
await call('DELETE', `/api/news/${rv.ID}`, { cookie: admin });

// kontributor tidak bisa menjadwalkan sendiri; editor bisa menyetujui dengan jadwal
r = await call('POST', '/api/news', { cookie: kon.cookie, body: { title: `Kontributor Jadwal ${run}`, content: '<p>x</p>', status: 'scheduled', publishAt: wibInput(3600) } });
check('kontributor: jadwal → tetap menunggu persetujuan', r.status === 201 && r.data.data.status === 'review' && !r.data.data.publishAt, r.data);
const kj = r.data.data || {};
r = await call('POST', `/api/news/${kj.ID}/review`, { cookie: edt.cookie, body: { keputusan: 'setujui', terbit_pada: wibInput(3600) } });
check('editor: setujui dengan jadwal terbit', r.status === 200 && r.data.data.status === 'scheduled' && r.data.data.isPublished === false && !!r.data.data.publishAt, r.data);
r = await call('PUT', `/api/news/${kj.ID}`, { cookie: edt.cookie, body: { status: 'draft' } });
check('jadwal dibatalkan (jadi draf) → waktu jadwal dihapus', r.status === 200 && r.data.data.status === 'draft' && !r.data.data.publishAt, r.data);
await call('DELETE', `/api/news/${kj.ID}`, { cookie: edt.cookie });

// ---------- rekomendasi ----------
{
  const sleep = (ms) => new Promise((res) => setTimeout(res, ms));
  const unsoed = (await call('GET', '/api/news/slug/unsoed-perkuat-sinergi-dengan-alumni-untuk-pengembangan-berkelanjutan?track=0')).data;
  if (unsoed?.ID) {
    r = await call('GET', `/api/news/${unsoed.ID}/related?limit=8`);
    const titles = (r.data || []).map((a) => `${a.title} ${a.tags}`.toLowerCase());
    check('rekomendasi: 8 berita terkait, tanpa berita itu sendiri, tanpa isi', r.status === 200 && r.data.length === 8 && !r.data.some((a) => a.ID === unsoed.ID) && r.data.every((a) => !a.content), r.data?.length);
    check('rekomendasi: berita terkait nyambung (≥4 dari 6 teratas tentang Unsoed/alumni)', titles.slice(0, 6).filter((t) => t.includes('unsoed') || t.includes('alumni')).length >= 4, titles.slice(0, 6));
  }
  check('rekomendasi: berita tidak ada → 404', (await call('GET', '/api/news/999999999/related')).status === 404);

  // Dua berita yang isinya tidak mirip, tetapi sering dibaca berurutan
  const mk = async (title, body, tags) => (await call('POST', '/api/news', { cookie: admin, body: { title, content: `<p>${body}</p>`, tags, category: catName, status: 'published' } })).data.data;
  const tok = `zx${run}`;
  const A = await mk(`Festival layang layang pantai ${run}`, 'Festival layang layang meriah di pantai selatan dengan ratusan peserta.', 'layang');
  const B = await mk(`Harga cabai naik di pasar ${run}`, 'Harga cabai rawit naik tajam menjelang akhir tahun di pasar tradisional.', 'cabai');
  const D1 = await mk(`Robotika ${tok} siswa juara nasional`, `Tim robotika ${tok} sekolah meraih juara lomba robot nasional kategori sensor.`, `robotika, ${tok}`);
  const D2 = await mk(`Robotika ${tok} latihan sensor ultrasonik`, `Ekstrakurikuler robotika ${tok} berlatih merakit sensor ultrasonik dan mikrokontroler.`, `robotika, ${tok}`);
  const D3 = await mk(`Robotika ${tok} wakili provinsi`, `Siswa robotika ${tok} mewakili provinsi pada kompetisi robot mikrokontroler.`, `robotika, ${tok}`);
  for (let i = 0; i < 3; i++) await call('POST', `/api/news/${B.ID}/view?prev=${A.ID}`);
  // indeks kemiripan dibangun ulang di latar belakang (paling lama ±10 detik)
  // tunggu sampai berita baru benar-benar masuk indeks (bukan hasil cadangan sekategori)
  let rel = [];
  let source = '';
  for (let t = 0; t < 60 && source !== 'isi'; t += 3) {
    const res = await call('GET', `/api/news/${D1.ID}/related?limit=8`);
    rel = res.data || [];
    source = res.headers.get('x-recommend-source');
    if (source !== 'isi') await sleep(3000);
  }
  check('rekomendasi: berita baru masuk indeks dalam ±10 detik', source === 'isi', source);
  check('rekomendasi: berita baru langsung masuk indeks (mirip → terkait)', rel.slice(0, 3).some((a) => a.ID === D2.ID) && rel.slice(0, 3).some((a) => a.ID === D3.ID), rel.map((a) => a.title));
  // Pengelompokan peristiwa: tiga berita robotika yang terbit berdekatan = satu peristiwa
  r = await call('GET', `/api/news/${D2.ID}/story`);
  const st = r.data?.story;
  const stIds = (st?.items || []).map((x) => x.id);
  check('peristiwa: tiga berita sejenis jadi satu linimasa', r.status === 200 && !!st && [D1.ID, D2.ID, D3.ID].every((id) => stIds.includes(id)) && st.size >= 3 && !!st.label, st);
  check('peristiwa: urut waktu terbit, berita yang dibuka ditandai', !!st && stIds.indexOf(D1.ID) < stIds.indexOf(D2.ID) && stIds.indexOf(D2.ID) < stIds.indexOf(D3.ID) && st.items.filter((x) => x.current).map((x) => x.id).join() === String(D2.ID) && st.items.every((x) => x.slug && x.title && !x.content), st?.items);
  r = await call('GET', `/api/news/${A.ID}/story`);
  check('peristiwa: berita yang berdiri sendiri tanpa linimasa', r.status === 200 && r.data.story === null, r.data);
  check('peristiwa: berita tidak ada → tanpa linimasa', (await call('GET', '/api/news/999999999/story')).data?.story === null);
  // Baca selanjutnya: kelanjutan peristiwa didahulukan, lalu "banyak dibaca setelah berita ini"
  r = await call('GET', `/api/news/${D1.ID}/next`);
  const nx = r.data || [];
  check('baca selanjutnya: kelanjutan peristiwa paling atas', r.status === 200 && nx[0]?.id === D2.ID && nx[0].reason === 'Kelanjutan peristiwa ini' && nx[1]?.id === D3.ID, nx.map((x) => [x.id, x.reason]));
  check('baca selanjutnya: tanpa berita itu sendiri, tanpa isi, ada alasan', nx.length >= 2 && nx.length <= 6 && !nx.some((x) => x.id === D1.ID) && nx.every((x) => x.slug && x.title && x.reason && !x.content), nx);
  r = await call('GET', `/api/news/${D3.ID}/next`);
  check('baca selanjutnya: berita terbaru peristiwa tidak menunjuk ke belakang sebagai kelanjutan', r.status === 200 && !(r.data || []).some((x) => x.reason === 'Kelanjutan peristiwa ini'), r.data?.map((x) => [x.id, x.reason]));
  r = await call('GET', `/api/news/${A.ID}/next`);
  check('baca selanjutnya: kunjungan berurutan (A → B)', r.status === 200 && (r.data || []).some((x) => x.id === B.ID && x.reason === 'Banyak dibaca setelah berita ini'), r.data?.map((x) => [x.id, x.reason]));
  check('baca selanjutnya: berita tidak ada → 404', (await call('GET', '/api/news/999999999/next')).status === 404);
  r = await call('GET', '/api/admin/ai', { cookie: admin });
  check('peristiwa: tercatat di ringkasan Algoritma', r.data?.stories?.count >= 1 && r.data.stories.recent.some((x) => x.latestId === D3.ID || x.size >= 3), r.data?.stories);
  r = await call('GET', `/api/news/${A.ID}/related?limit=8`);
  check('rekomendasi: "pembaca juga membaca" (sering dibaca berurutan → terkait)', r.data.slice(0, 3).some((a) => a.ID === B.ID), r.data.map((a) => a.title));
  check('rekomendasi: prev tidak valid diabaikan', (await call('POST', `/api/news/${B.ID}/view?prev=999999999`)).status === 200);

  // Trending: yang ramai hari ini naik, meski berita lain total tayangannya jauh lebih besar
  for (let i = 0; i < 12; i++) await call('POST', `/api/news/${D3.ID}/view`);
  // skor "naik daun" disimpan ±20 detik: tunggu sampai dihitung ulang dengan 12 tayangan baru
  let naik;
  for (let t = 0; t < 36 && !(naik?.recent >= 12); t += 3) {
    r = await call('GET', '/api/admin/ai', { cookie: admin });
    naik = (r.data?.trending?.items || []).find((x) => x.id === D3.ID);
    if (!(naik?.recent >= 12)) await sleep(3000);
  }
  check('trending naik daun: berita baru yang melonjak punya z-score tinggi', !!naik && naik.recent >= 12 && naik.z >= 1 && naik.expected < naik.recent, naik || r.data?.trending);
  r = await call('GET', '/api/news/trending?limit=5');
  check('trending: berita yang ramai hari ini naik', r.status === 200 && r.data.slice(0, 3).some((a) => a.ID === D3.ID), r.data.map((a) => `${a.title} (${a.viewCount})`));

  // Kualitas baca: dikirim browser (teks JSON lewat sendBeacon) saat pembaca meninggalkan halaman
  const beacon = (path, obj) => call('POST', path, { form: typeof obj === 'string' ? obj : JSON.stringify(obj), headers: { 'Content-Type': 'text/plain' } });
  r = await beacon(`/api/news/${D3.ID}/engagement`, { s: 240, d: 0.97 });
  check('kualitas baca: dibaca tuntas → skor tinggi', r.status === 200 && r.data.fullRead === true && r.data.quality >= 0.95, r.data);
  r = await beacon(`/api/news/${D3.ID}/engagement`, { s: 2, d: 0.05 });
  check('kualitas baca: langsung ditinggal → skor rendah, bukan tuntas', r.status === 200 && r.data.fullRead === false && r.data.quality < 0.1, r.data);
  r = await beacon(`/api/news/${D3.ID}/engagement`, { s: 1e9, d: 99 });
  check('kualitas baca: angka ngawur dibatasi', r.status === 200 && r.data.quality <= 1, r.data);
  check('kualitas baca: isi rusak ditolak', (await beacon(`/api/news/${D3.ID}/engagement`, 'bukan json')).status === 400);
  check('kualitas baca: berita tidak ada → 404', (await beacon('/api/news/999999999/engagement', { s: 10, d: 0.5 })).status === 404);
  r = await call('GET', '/api/admin/ai', { cookie: admin });
  check('kualitas baca: tercatat di ringkasan Algoritma', r.data?.engagement?.visits >= 3 && r.data.engagement.fullReadRate > 0 && r.data.engagement.avgSeconds > 0, r.data?.engagement);

  // Pilihan untuk Anda tanpa akun: riwayat baca dikirim dari browser, tidak disimpan server
  const nowMs = Date.now();
  r = await beacon('/api/news/for-you?limit=6', { history: [{ id: D1.ID, t: nowMs, q: 0.9 }, { id: D2.ID, t: nowMs - 60000, q: 0 }] });
  check('untuk anda (tamu): menyarankan berita sejenis yang belum dibaca', r.status === 200 && r.data.some((a) => a.ID === D3.ID) && !r.data.some((a) => a.ID === D1.ID || a.ID === D2.ID), r.data?.map?.((a) => a.title));
  check('untuk anda (tamu): tanpa isi berita', r.data.every((a) => !a.content));
  r = await beacon('/api/news/for-you', { history: [{ id: D1.ID, t: nowMs }] });
  check('untuk anda (tamu): riwayat < 2 → kosong', r.status === 200 && Array.isArray(r.data) && r.data.length === 0, r.data);
  r = await beacon('/api/news/for-you', { history: Array.from({ length: 200 }, (_, i) => ({ id: i + 1, t: nowMs + 1e12, q: -5 })) });
  check('untuk anda (tamu): riwayat kebanyakan/aneh tetap aman', r.status === 200 && Array.isArray(r.data), r.status);
  check('untuk anda (tamu): isi rusak ditolak', (await beacon('/api/news/for-you', '{"history":')).status === 400);

  // CTR blok rekomendasi
  check('ctr: tayang blok dicatat', (await beacon('/api/reco/track', { imp: ['related', 'trending', 'related'] })).status === 200);
  check('ctr: klik blok dicatat', (await beacon('/api/reco/track', { click: 'related' })).status === 200);
  check('ctr: blok tak dikenal ditolak', (await beacon('/api/reco/track', { imp: ['iklan'], click: 'x' })).status === 400);
  r = await call('GET', '/api/admin/ai', { cookie: admin });
  const relBlock = (r.data?.reco || []).find((b) => b.block === 'related');
  check('ctr: tampil di ringkasan Algoritma', !!relBlock && relBlock.impressions7 >= 1 && relBlock.clicks7 >= 1 && relBlock.ctr7 > 0 && (r.data.reco || []).map((b) => b.block).join() === 'related,foryou,trending,story,next', r.data?.reco);

  // Pilihan untuk Anda: dari riwayat baca, tanpa yang sudah dibaca
  for (const d of [D1, D2]) await call('POST', '/api/user/history', { cookie: user, body: { news_id: d.ID } });
  r = await call('GET', '/api/user/recommendations?limit=6', { cookie: user });
  check('untuk anda: menyarankan berita sejenis yang belum dibaca', r.status === 200 && r.data.some((a) => a.ID === D3.ID) && !r.data.some((a) => a.ID === D1.ID || a.ID === D2.ID), r.data?.map?.((a) => a.title));
  check('untuk anda: perlu login', (await call('GET', '/api/user/recommendations')).status === 401);
  const fresh = cookieOf(await call('POST', '/api/auth/register', { body: { name: 'Pembaca Baru', email: `baru-${run}@contoh.id`, password: 'rahasia123' } }));
  check('untuk anda: pembaca tanpa riwayat → kosong (bagian disembunyikan)', Array.isArray((await call('GET', '/api/user/recommendations', { cookie: fresh })).data) && (await call('GET', '/api/user/recommendations', { cookie: fresh })).data.length === 0);
  await call('DELETE', '/api/user/history', { cookie: user });

  // Uji A/B judul: hadiah = klik yang diikuti baca berkualitas
  {
    const hl = () => call('GET', `/api/news/${D3.ID}/headline`, { cookie: admin });
    const active = async () => ((await call('GET', '/api/headlines/active')).data || []).find((e) => e.id === D3.ID);
    check('uji judul: perlu login staf untuk melihat hasil', (await call('GET', `/api/news/${D3.ID}/headline`)).status === 401);
    check('uji judul: belum diuji', (await hl()).data?.active === false);
    r = await call('PUT', `/api/news/${D3.ID}`, { cookie: admin, body: { altTitle: `  ${D3.title.toUpperCase()} ` } });
    check('uji judul: judul alternatif = judul utama diabaikan', r.status === 200 && r.data.data.altTitle === '', r.data?.data?.altTitle);
    const alt = `Siswa robotika ${tok} tembus final nasional`;
    r = await call('PUT', `/api/news/${D3.ID}`, { cookie: admin, body: { altTitle: alt } });
    check('uji judul: judul alternatif disimpan', r.status === 200 && r.data.data.altTitle === alt, r.data?.data?.altTitle);
    let e = await active();
    check('uji judul: muncul di daftar uji aktif (publik) tanpa isi berita', !!e && e.alt === alt && e.title === D3.title && e.slug === D3.slug && e.variants.length === 2 && e.variants.every((v) => v.impressions === 0) && !('content' in e), e);
    for (let i = 0; i < 3; i++) await beacon('/api/headlines/track', { imp: [{ id: D3.ID, v: 1 }] });
    for (let i = 0; i < 3; i++) await beacon('/api/headlines/track', { imp: [{ id: D3.ID, v: 0 }, { id: D3.ID, v: 0 }] });
    await beacon('/api/headlines/track', { click: { id: D3.ID, v: 1 } });
    await beacon('/api/headlines/track', { imp: [{ id: D3.ID, v: 5 }, { id: A.ID, v: 1 }] });
    check('uji judul: isi rusak ditolak', (await beacon('/api/headlines/track', '{"imp":')).status === 400);
    r = await beacon(`/api/news/${D3.ID}/engagement`, { s: 240, d: 0.97, hv: 1 });
    check('uji judul: laporan baca membawa varian', r.status === 200 && r.data.quality >= 0.5, r.data);
    await beacon(`/api/news/${D3.ID}/engagement`, { s: 2, d: 0.05, hv: 0 }); // langsung ditinggal → bukan baca baik
    r = await hl();
    const ex = r.data?.experiment;
    check('uji judul: tayang, klik & baca baik tercatat per varian', r.data?.active === true && ex.variants[1].impressions === 3 && ex.variants[1].clicks === 1 && ex.variants[1].goodReads === 1 && ex.variants[0].impressions === 3 && ex.variants[0].goodReads === 0, ex?.variants);
    check('uji judul: varian ngawur & berita yang tidak diuji diabaikan', ex.variants.reduce((s, v) => s + v.impressions, 0) === 6, ex?.variants);
    check('uji judul: peluang judul alternatif unggul > 50%, pemenang belum diumumkan (data sedikit)', ex.chanceAlt > 0.5 && ex.winner === -1, [ex?.chanceAlt, ex?.winner]);
    r = await call('GET', '/api/admin/ai', { cookie: admin });
    check('uji judul: tercatat di ringkasan Algoritma', r.data?.headlines?.items?.some((x) => x.id === D3.ID), r.data?.headlines);
    await call('PUT', `/api/news/${D3.ID}`, { cookie: admin, body: { title: `${D3.title} (diperbarui)` } });
    check('uji judul: hasil direset saat judul diganti', (await hl()).data?.experiment?.variants?.every((v) => v.impressions === 0 && v.goodReads === 0));
    await call('PUT', `/api/news/${D3.ID}`, { cookie: admin, body: { altTitle: '' } });
    check('uji judul: dihentikan → hilang dari daftar uji aktif', !(await active()) && (await hl()).data?.active === false);
  }
  for (const d of [A, B, D1, D2, D3]) await call('DELETE', `/api/news/${d.ID}`, { cookie: admin });
}

// ---------- masuk dengan Google (CI memakai server Google tiruan; tanpa pengaturan: tombol disembunyikan) ----------
{
  const st = await call('GET', '/api/auth/google/status');
  check('google: status tersedia', st.status === 200 && typeof st.data.enabled === 'boolean', st.data);
  if (!st.data.enabled) {
    r = await call('GET', '/api/auth/google', { redirect: 'manual' });
    check('google: belum diatur → kembali ke login dengan pesan', r.status === 302 && /\/login\?error=google-off$/.test(r.headers.get('location') || ''), r.headers.get('location'));
  } else {
    const FAKE = process.env.FAKE_GOOGLE || 'http://localhost:3999';
    const setUser = (u) => fetch(FAKE + '/set-user', { method: 'POST', body: JSON.stringify(u) });
    const cookiesOf = (res) => (res.headers.getSetCookie?.() || []).map((c) => c.split(';')[0]);
    // Jalankan seluruh alur: situs → Google → callback → kembali ke situs
    const flow = async (next = '', tamper = false) => {
      const start = await call('GET', `/api/auth/google${next ? `?next=${encodeURIComponent(next)}` : ''}`, { redirect: 'manual' });
      const state = cookiesOf(start).find((c) => c.startsWith('g_state='));
      const google = await fetch(start.headers.get('location'), { redirect: 'manual' });
      let back = new URL(google.headers.get('location'));
      if (tamper) back.searchParams.set('state', 'state-palsu');
      const cb = await call('GET', back.pathname + back.search, { redirect: 'manual', cookie: state });
      return { start, state, cb, session: cookiesOf(cb).find((c) => c.startsWith('auth_token=') && c.length > 12), location: cb.headers.get('location') || '' };
    };
    let f = await flow('/berita/contoh');
    const authUrl = new URL(f.start.headers.get('location'));
    check('google: diarahkan ke Google dengan client_id, redirect_uri, scope & state', f.start.status === 302 && authUrl.searchParams.get('client_id') === 'uji-client' && authUrl.searchParams.get('redirect_uri').endsWith('/api/auth/google/callback') && authUrl.searchParams.get('scope') === 'openid email profile' && authUrl.searchParams.get('state')?.length === 32 && !!f.state, authUrl.toString());
    check('google: masuk & kembali ke halaman asal', f.cb.status === 302 && !!f.session && f.location.endsWith('/berita/contoh'), [f.cb.status, f.location]);
    let me = await call('GET', '/api/auth/profile', { cookie: f.session });
    const googleUserId = me.data.id;
    check('google: akun pembaca dibuat dari profil Google', me.status === 200 && me.data.email === 'google-uji@contoh.id' && me.data.name === 'Pengguna Google Uji' && me.data.role === 'user', me.data);
    {
      const row = (await call('GET', '/api/admin/users?role=user&q=google-uji%40contoh.id', { cookie: admin })).data[0] || {};
      check('google: akun baru tercatat sudah masuk (bukan "Belum pernah")', !!row.lastLoginAt, row);
    }
    f = await flow();
    me = await call('GET', '/api/auth/profile', { cookie: f.session });
    {
      // akun Google belum punya password: boleh membuatnya sekali tanpa password lama
      const gp = `google-baru-${run}@contoh.id`;
      await setUser({ sub: `google-baru-${run}`, email: gp, email_verified: true, name: 'Pembaca Google' });
      const s = (await flow()).session;
      const set = (oldPassword, newPassword) => call('PUT', '/api/auth/password', { cookie: s, body: { oldPassword, newPassword } });
      check('google: akun baru ditandai belum punya password', (await call('GET', '/api/auth/profile', { cookie: s })).data.hasPassword === false);
      check('password: lebih dari 72 karakter ditolak dengan jelas', (await set('', 'x'.repeat(73))).status === 400);
      check('google: membuat password pertama tanpa password lama', (await set('', 'password-pertama')).status === 200 && (await call('GET', '/api/auth/profile', { cookie: s })).data.hasPassword === true);
      check('google: berikutnya password lama wajib benar', (await set('', 'password-kedua')).status === 401 && (await set('password-pertama', 'password-kedua')).status === 200);
      check('google: bisa masuk dengan email & password', (await call('POST', '/api/auth/login', { body: { email: gp, password: 'password-kedua' } })).status === 200);
      await setUser({ sub: 'google-uji-1', email: 'google-uji@contoh.id', email_verified: true, name: 'Pengguna Google Uji' });
      f = await flow();
      me = await call('GET', '/api/auth/profile', { cookie: f.session });
    }
    check('google: masuk lagi → akun yang sama (tidak dobel), ke halaman akun', me.data.id === googleUserId && f.location.endsWith('/user'), [me.data.id, f.location]);
    // akun lama dengan email sama otomatis tersambung
    const existingEmail = `lama-google-${run}@contoh.id`;
    await call('POST', '/api/auth/register', { body: { name: 'Akun Lama', email: existingEmail, password: 'rahasia123' } });
    await setUser({ sub: `google-lama-${run}`, email: existingEmail.toUpperCase(), email_verified: true, name: 'Nama Google' });
    f = await flow();
    me = await call('GET', '/api/auth/profile', { cookie: f.session });
    check('google: email yang sudah terdaftar tersambung ke akun lama', me.data.email === existingEmail && me.data.name === 'Akun Lama', me.data);
    // staf diarahkan ke dashboard
    await setUser({ sub: `google-admin-${run}`, email: ADMIN.email, email_verified: true });
    f = await flow();
    check('google: staf diarahkan ke dashboard', f.location.endsWith('/dashboard') && !!f.session, f.location);
    // keamanan
    await setUser({ sub: 'google-uji-1', email: 'google-uji@contoh.id', email_verified: true });
    f = await flow('', true);
    check('google: state palsu ditolak (tanpa sesi)', !f.session && /\/login\?error=google$/.test(f.location), f.location);
    f = await flow('//situs-jahat.example/curi');
    check('google: tujuan ke situs lain diabaikan', !f.location.includes('situs-jahat') && f.location.endsWith('/user'), f.location);
    await setUser({ sub: `google-belum-${run}`, email: `belum-${run}@contoh.id`, email_verified: false });
    f = await flow();
    check('google: email belum terverifikasi ditolak', !f.session && f.location.endsWith('/login?error=google-email'), f.location);
    r = await call('GET', '/api/auth/google/callback?code=kode-uji&state=x', { redirect: 'manual' });
    check('google: callback tanpa cookie state ditolak', r.status === 302 && (r.headers.get('location') || '').endsWith('/login?error=google'));
    await setUser({ sub: 'google-uji-1', email: 'google-uji@contoh.id', email_verified: true });
  }
}

// ---------- berita terjadwal terbit otomatis ----------
{
  let live = false;
  for (let t = 0; t < 200 && !live; t += 5) {
    live = (await call('GET', `/api/news/slug/${sn.slug}`)).status === 200;
    if (!live) await new Promise((res) => setTimeout(res, 5000));
  }
  check('jadwal: berita terbit otomatis pada waktunya', live);
  const logs2 = (await call('GET', `/api/admin/activity?type=berita&target_id=${sn.ID}`, { cookie: admin })).data;
  check('jadwal: terbit otomatis tercatat di riwayat', logs2.some((l) => l.action === 'terbitkan' && l.userName === 'Sistem (jadwal)'), logs2);
  await call('DELETE', `/api/news/${sn.ID}`, { cookie: admin });
}

// ---------- newsletter (CI memakai server email tiruan; tanpa SMTP: pendaftar hanya disimpan) ----------
{
  const post = (path, body, cookie) => call('POST', path, { body, cookie });
  const st = await call('GET', '/api/admin/newsletter/status', { cookie: admin });
  check('newsletter: status hanya untuk admin', st.status === 200 && (await call('GET', '/api/admin/newsletter/status', { cookie: user })).status === 403 && (await post('/api/admin/newsletter/uji', { email: 'a@contoh.id' }, user)).status === 403);
  const reader = `newsletter-${run}@contoh.id`;
  check('newsletter: email tidak valid ditolak', (await post('/api/newsletter', { email: 'a.b@contoh' })).status === 400);
  r = await post('/api/newsletter', { email: reader });
  const again = await post('/api/newsletter', { email: reader });
  check('newsletter: daftar ulang dijawab sama (tidak membocorkan pelanggan)', r.status === 200 && again.status === 200 && r.data.message === again.data.message, r.data);
  const row = async () => (await call('GET', '/api/admin/newsletter', { cookie: admin })).data.find((s) => s.email === reader);
  const first = await row();
  check('newsletter: belum aktif sebelum konfirmasi, token tidak tampil', first && !first.confirmed_at && !JSON.stringify(first).toLowerCase().includes('token'), first);
  check('newsletter: tautan palsu ditolak', (await post('/api/newsletter/konfirmasi', { token: 'x'.repeat(48) })).status === 404 && (await post('/api/newsletter/konfirmasi', { token: '' })).status === 404 && (await post('/api/newsletter/berhenti', { token: '' })).status === 400);
  if (!st.data.configured) {
    r = await post('/api/admin/newsletter/uji', { email: reader }, admin);
    check('newsletter: tanpa SMTP, email uji menjelaskan yang kurang', r.status === 400 && r.data.error.includes('SMTP_HOST'), r.data);
  } else {
    const inbox = async (to, n) => {
      let list = [];
      for (let i = 0; i < 60 && list.length < n; i++) {
        list = await (await fetch(`http://localhost:2526/?to=${encodeURIComponent(to)}`)).json();
        if (list.length < n) await new Promise((res) => setTimeout(res, 500));
      }
      return list;
    };
    let mails = await inbox(reader, 1);
    const token = /konfirmasi\?token=([0-9a-f]{48})/.exec(mails[0]?.text || '')?.[1];
    check('newsletter: email konfirmasi terkirim satu kali', mails.length === 1 && !!token && mails[0].html.includes(token), mails.map((m) => m.headers));
    check('newsletter: konfirmasi', (await post('/api/newsletter/konfirmasi', { token })).status === 200 && !!(await row()).confirmed_at);
    mails = await inbox(reader, 2);
    const ed = mails[1];
    check('newsletter: edisi pertama langsung terkirim berisi berita', !!ed && (ed.html.match(/\/berita\//g) || []).length >= 3 && ed.html.includes('berhenti?token=' + token), ed?.headers);
    check('newsletter: tombol berhenti di aplikasi email', ed?.headers['list-unsubscribe']?.includes('/api/newsletter/berhenti?token=' + token) && ed.headers['list-unsubscribe-post'] === 'List-Unsubscribe=One-Click', ed?.headers);
    check('newsletter: edisi tercatat', !!(await row()).last_edition);
    // pengelolaan dari akun: hanya langganan dengan email akun itu sendiri
    const mine = (method) => call(method, '/api/user/newsletter', { cookie: user });
    r = await mine('GET');
    check('newsletter akun: belum berlangganan', r.status === 200 && r.data.status === 'tidak' && r.data.email.includes('@'), r.data);
    const own = r.data.email;
    await post('/api/newsletter', { email: own });
    check('newsletter akun: menunggu konfirmasi', (await mine('GET')).data.status === 'menunggu');
    const ownToken = /konfirmasi\?token=([0-9a-f]{48})/.exec((await inbox(own, 1))[0]?.text || '')?.[1];
    await post('/api/newsletter/konfirmasi', { token: ownToken });
    check('newsletter akun: aktif', (await mine('GET')).data.status === 'aktif');
    check('newsletter akun: berhenti dari akun, pelanggan lain tetap', (await mine('DELETE')).status === 200 && (await mine('GET')).data.status === 'tidak' && !!(await row()));
    check('newsletter akun: tamu ditolak', (await call('DELETE', '/api/user/newsletter')).status === 401);
    // alamat yang ditolak tidak menahan pelanggan lain
    const bad = `ditolak-${run}@contoh.id`, next = `berikut-${run}@contoh.id`;
    await post('/api/newsletter', { email: bad });
    await post('/api/newsletter', { email: next });
    check('newsletter: alamat ditolak tidak menahan antrean', (await inbox(next, 1)).length === 1);
    check('newsletter: email uji', (await post('/api/admin/newsletter/uji', { email: `percobaan-${run}@contoh.id` }, admin)).status === 200 && (await inbox(`percobaan-${run}@contoh.id`, 1)).length === 1);
    r = await post('/api/admin/newsletter/uji', { email: bad }, admin);
    check('newsletter: email uji yang gagal menampilkan alasannya', r.status === 502 && r.data.error.includes('User unknown'), r.data);
    check('newsletter: membuka tautan berhenti (GET) tidak menghapus', (await call('GET', `/api/newsletter/berhenti?token=${token}`, { redirect: 'manual' })).status === 302 && !!(await row()));
    r = await fetch(BASE + `/api/newsletter/berhenti?token=${token}`, { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: 'List-Unsubscribe=One-Click' });
    check('newsletter: berhenti sekali klik menghapus alamat', r.status === 200 && !(await row()));
    check('newsletter: berhenti dua kali tetap berhasil', (await post('/api/newsletter/berhenti', { token })).status === 200);
    check('newsletter: tidak ada kiriman ganda', (await inbox(reader, 2)).length === 2);
  }
}

// ---------- pendaftaran kontributor: daftar → ditolak → daftar lagi → disetujui → peringkat bulanan ----------
{
  const signup = async (tag) => {
    const mail = `calon-${tag.toLowerCase()}-${run}@contoh.id`;
    const res = await call('POST', '/api/auth/register', { body: { name: `Calon ${tag} ${run}`, email: mail, password: 'rahasia123' } });
    return { id: res.data.user?.id, name: `Calon ${tag} ${run}`, email: mail, cookie: cookieOf(res) };
  };
  const apply = (who, body) => call('POST', '/api/contributors/apply', { cookie: who?.cookie, body });
  const mineOf = async (who) => (await call('GET', '/api/contributors/me', { cookie: who.cookie })).data;
  const form = { kind: 'mahasiswa', campus: `  Universitas   Uji ${run} `, unit: 'Teknik Informatika', phone: '0812-3456-7890', reason: 'Kegiatan himpunan <b>', sampleUrl: 'https://contoh.id/tulisan' };
  const calon = await signup('Satu');
  const applicants = async () => (await call('GET', '/api/admin/stats', { cookie: admin })).data.applicants;
  const before = await applicants();

  check('kontributor daftar: tamu ditolak', (await apply(null, form)).status === 401);
  for (const [why, bad] of [['peran', { kind: 'artis' }], ['kampus', { campus: 'A' }], ['nomor kosong', { phone: '' }], ['nomor rumah', { phone: '0281 641000' }], ['tautan', { sampleUrl: 'javascript:alert(1)' }], ['cerita terlalu panjang', { reason: 'x'.repeat(1001) }]]) {
    r = await apply(calon, { ...form, ...bad });
    check(`kontributor daftar: isian salah ditolak (${why})`, r.status === 400 && r.data.message.length > 10, r.data);
  }
  check('kontributor daftar: belum mendaftar → status kosong', (await mineOf(calon)).application === null);
  r = await apply(calon, form);
  const ap = r.data.application || {};
  check('kontributor daftar: terkirim, nomor & kampus dirapikan', r.status === 201 && ap.status === 'baru' && ap.phone === '6281234567890' && ap.campus === `Universitas Uji ${run}`, r.data);
  check('kontributor daftar: angka di dashboard admin bertambah', (await applicants()) === before + 1);
  check('kontributor daftar: angka pendaftar tidak terlihat editor', (await call('GET', '/api/admin/stats', { cookie: edt.cookie })).data.applicants === 0);
  r = await apply(calon, { ...form, unit: 'Sistem Informasi' });
  const note = `Pendaftaran kontributor baru: ${calon.name}`;
  const told = async () => (await call('GET', '/api/user/notifications', { cookie: admin })).data;
  const count = (d) => (JSON.stringify(d).match(new RegExp(note, 'g')) || []).length;
  check('kontributor daftar: memperbaiki isian tidak membuat pendaftaran ganda', r.status === 201 && r.data.application.id === ap.id && r.data.application.unit === 'Sistem Informasi' && (await applicants()) === before + 1, r.data);
  check('kontributor daftar: admin diberi tahu sekali saja', count(await told()) === 1);

  const list = (status) => call('GET', `/api/admin/contributors?status=${status}&q=${encodeURIComponent(calon.email)}`, { cookie: admin });
  r = await list('baru');
  check('kontributor admin: pendaftar ada di daftar, isian tidak diubah', r.status === 200 && r.data.total === 1 && r.data.data[0].email === calon.email && r.data.data[0].reason === 'Kegiatan himpunan <b>' && r.data.counts.baru === 1, r.data);
  const review = (body, cookie = admin) => call('PUT', `/api/admin/contributors/${ap.id}`, { cookie, body });
  for (const [who, cookie] of [['pendaftar', calon.cookie], ['editor', edt.cookie]]) {
    check(`kontributor admin: ${who} tidak bisa melihat daftar`, (await call('GET', '/api/admin/contributors', { cookie })).status === 403);
    check(`kontributor admin: ${who} tidak bisa menyetujui`, (await review({ status: 'disetujui' }, cookie)).status === 403);
  }
  check('kontributor admin: menolak wajib beralasan', (await review({ status: 'ditolak' })).status === 400);
  check('kontributor admin: keputusan aneh ditolak', (await review({ status: 'admin' })).status === 400);
  check('kontributor admin: pendaftaran tak ada → 404', (await call('PUT', '/api/admin/contributors/99999999', { cookie: admin, body: { status: 'disetujui' } })).status === 404);
  r = await review({ status: 'ditolak', note: 'Nama kampus belum lengkap.' });
  let st = await mineOf(calon);
  check('kontributor admin: ditolak, alasannya dibaca pendaftar', r.status === 200 && st.application.status === 'ditolak' && st.application.note === 'Nama kampus belum lengkap.' && st.canWrite === false, st);
  check('kontributor ditolak: alasannya masuk Kotak Masuk', JSON.stringify((await call('GET', '/api/user/notifications', { cookie: calon.cookie })).data).includes('Nama kampus belum lengkap.'));
  r = await apply(calon, form);
  check('kontributor ditolak: boleh mendaftar lagi', r.status === 201 && r.data.application.id === ap.id && r.data.application.status === 'baru' && r.data.application.note === '' && !r.data.application.reviewedAt, r.data);

  const write = (who, title) => call('POST', '/api/news', { cookie: who.cookie, body: { title, content: '<p>Isi berita kampus.</p>', category: catName, status: 'published' } });
  check('kontributor: sebelum disetujui belum bisa menulis', (await write(calon, `Terlalu Cepat ${run}`)).status === 403);
  const twice = await Promise.all([review({ status: 'disetujui' }), review({ status: 'disetujui' })]);
  check('kontributor admin: disetujui; dua klik bersamaan hanya berlaku sekali', twice.map((x) => x.status).sort().join() === '200,409', twice.map((x) => x.data));
  st = await mineOf(calon);
  check('kontributor disetujui: langsung bisa menulis tanpa masuk ulang', st.canWrite === true && st.role === 'kontributor' && st.application.status === 'disetujui', st);
  check('kontributor disetujui: tidak bisa ditolak dari sini', (await review({ status: 'ditolak', note: 'berubah pikiran' })).status === 409);
  check('kontributor disetujui: mendaftar lagi ditolak', (await apply(calon, form)).status === 409);
  check('kontributor: keputusan tercatat di riwayat', (await call('GET', '/api/admin/activity?limit=50', { cookie: admin })).status === 200 && JSON.stringify((await call('GET', '/api/admin/activity?type=pengguna&limit=50', { cookie: admin })).data).includes(`Pendaftaran kontributor dari Universitas Uji ${run} disetujui`));
  if ((await call('GET', '/api/admin/newsletter/status', { cookie: admin })).data.configured) {
    let mails = [];
    for (let i = 0; i < 40 && mails.length < 2; i++) {
      mails = await (await fetch(`http://localhost:2526/?to=${encodeURIComponent(calon.email)}`)).json();
      if (mails.length < 2) await new Promise((res) => setTimeout(res, 500));
    }
    const all = mails.map((m) => m.text).join('\n');
    check('kontributor: email keputusan terkirim (ditolak & disetujui)', mails.length === 2 && all.includes('Nama kampus belum lengkap.') && all.includes('/dashboard/news/create') && all.includes('/kontributor'), mails.map((m) => m.headers));
  }

  // peringkat: hanya berita yang sudah TERBIT yang dihitung
  const month = new Date(Date.now() + 7 * 3600e3).toISOString().slice(0, 7);
  const board = async (bulan = month) => (await call('GET', `/api/contributors/top?limit=50&bulan=${bulan}`)).data;
  const rankOf = async () => (await board()).data.find((x) => x.name === calon.name);
  const ids = [];
  for (const n of [1, 2]) ids.push((await write(calon, `Berita Kampus ${n} ${run}`)).data.data?.ID);
  check('peringkat: berita yang menunggu persetujuan belum dihitung', !(await rankOf()));
  for (const id of ids) await call('POST', `/api/news/${id}/review`, { cookie: edt.cookie, body: { keputusan: 'setujui' } });
  let rk = await rankOf();
  check('peringkat: dua berita terbit dihitung, lengkap dengan kampus', rk?.articles === 2 && rk.campus === `Universitas Uji ${run}` && rk.rank >= 1, rk);
  const top = await board();
  check('peringkat: terbanyak di atas, tanpa data pribadi', top.data.every((x, i) => i === 0 || top.data[i - 1].articles >= x.articles) && !/@|628|phone|email/.test(JSON.stringify(top.data)) && /^\w+ \d{4}$/.test(top.label), top);
  check('peringkat: bulan lain tidak ikut', !(await board('2020-01')).data.length);
  check('peringkat: bulan salah ditolak', (await call('GET', '/api/contributors/top?bulan=12-2026')).status === 400);
  await call('DELETE', `/api/news/${ids[0]}`, { cookie: admin });
  rk = await rankOf();
  check('peringkat: berita yang dihapus tidak dihitung', rk?.articles === 1, rk);
  await call('DELETE', `/api/news/${ids[1]}`, { cookie: admin });

  r = await call('PUT', '/api/admin/settings', { cookie: admin, body: { contributor_contest: `Sayembara uji ${run}` } });
  check('sayembara: pengumuman tersimpan', r.status === 200 && r.data.contributor_contest === `Sayembara uji ${run}`, r.data);
  await call('PUT', '/api/admin/settings', { cookie: admin, body: { contributor_contest: '' } });

  check('hapus akun kontributor: pendaftarannya ikut terhapus', (await call('DELETE', `/api/admin/users/${calon.id}`, { cookie: admin })).status === 200 && (await list('')).data.total === 0);
}

// ---------- CORS ----------
r = await call('OPTIONS', '/api/news', { headers: { Origin: 'http://localhost:4321', 'Access-Control-Request-Method': 'PUT' } });
check('CORS frontend diizinkan', r.headers.get('access-control-allow-origin') === 'http://localhost:4321' && r.headers.get('access-control-allow-credentials') === 'true');
r = await call('GET', '/api/news?limit=1', { headers: { Origin: 'https://situs-jahat.example' } });
check('CORS situs lain ditolak', r.headers.get('access-control-allow-origin') !== 'https://situs-jahat.example');

// ---------- bersih-bersih ----------
check('hapus komentar', (await call('DELETE', `/api/comments/${cm.data.data?.ID}`, { cookie: admin })).status === 200);
for (const id of [art.ID, twin.data.data?.ID, draftArt.ID]) check(`hapus berita #${id}`, (await call('DELETE', `/api/news/${id}`, { cookie: admin })).status === 200);
check('berita terhapus hilang', (await call('GET', `/api/news/slug/slug-baru-${run}`)).status === 404);
check('berita terhapus tak bisa dialihkan', (await call('GET', `/api/news/resolve/${art.slug}`)).status === 404);
for (const c of [cat, cat2]) check(`hapus kategori #${c.data.ID}`, (await call('DELETE', `/api/categories/${c.data.ID}`, { cookie: admin })).status === 200);
check('logout menghapus cookie', /auth_token=;/.test((await call('POST', '/api/auth/logout')).headers.get('set-cookie') || ''));

console.log(`\nLULUS ${pass}, GAGAL ${failures.length}`);
failures.forEach((f) => console.log('  ✗ ' + f));
if (process.env.GITHUB_ACTIONS) console.log(`::${failures.length ? 'error' : 'notice'}::API lulus ${pass}, gagal ${failures.length}%0A${failures.join('%0A')}`);
process.exit(failures.length ? 1 : 0);
