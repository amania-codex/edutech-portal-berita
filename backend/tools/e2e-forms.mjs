// Uji semua form lewat browser sungguhan (Chrome headless, tanpa dependensi).
//
//   BASE_URL=http://localhost:8099 ADMIN_PASSWORD=... node tools/e2e-forms.mjs
//
// Mengisi dan mengirim setiap form seperti pengguna, lalu memeriksa hasilnya langsung tampil
// di situs. Membuat lalu menghapus data uji: hanya untuk server uji, bukan situs produksi.
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const BASE = process.env.BASE_URL || 'http://localhost:8099';
if (!/^https?:\/\/(localhost|127\.0\.0\.1)(:|\/|$)/.test(BASE)) {
  console.error('Ditolak: hanya untuk server uji di localhost.');
  process.exit(2);
}
const ADMIN = { email: process.env.ADMIN_EMAIL || 'admin@edutech.id', password: process.env.ADMIN_PASSWORD || 'admin123' };
const CHROME = process.env.CHROME_BIN || (process.platform === 'win32' ? 'C:/Program Files/Google/Chrome/Application/chrome.exe' : 'google-chrome');
const run = Date.now().toString(36);
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'e2e-'));
const image = path.join(tmp, 'foto.png');
fs.writeFileSync(image, Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64'));

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const chrome = spawn(CHROME, ['--headless=new', '--no-sandbox', '--disable-gpu', '--no-first-run', '--remote-debugging-port=9334', `--user-data-dir=${tmp}/profil`, 'about:blank'], { stdio: 'ignore' });
let targets;
for (let i = 0; i < 80 && !targets?.length; i++) {
  try { targets = (await (await fetch('http://127.0.0.1:9334/json')).json()).filter((t) => t.type === 'page'); } catch { /* belum siap */ }
  await sleep(250);
}
const ws = new WebSocket(targets[0].webSocketDebuggerUrl);
await new Promise((r) => { ws.onopen = r; });
let seq = 0;
const pending = new Map();
const jsErrors = [];
let onLoad = null;
const nativeDialogs = []; // dialog bawaan browser (alert/confirm) — seharusnya tidak pernah muncul
ws.onmessage = ({ data }) => {
  const m = JSON.parse(data);
  if (m.id) { pending.get(m.id)?.(m); pending.delete(m.id); return; }
  if (m.method === 'Runtime.exceptionThrown') jsErrors.push(m.params.exceptionDetails.exception?.description?.split('\n')[0] || m.params.exceptionDetails.text);
  if (m.method === 'Page.loadEventFired') onLoad?.();
  if (m.method === 'Page.javascriptDialogOpening') { if (m.params.type !== 'beforeunload') nativeDialogs.push(`${m.params.type}: ${m.params.message}`); send('Page.handleJavaScriptDialog', { accept: true }); }
};
const send = (method, params = {}) => new Promise((r) => { const id = ++seq; pending.set(id, r); ws.send(JSON.stringify({ id, method, params })); });
async function ev(expression) {
  const r = await send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  if (r.result?.exceptionDetails) return `GALAT: ${(r.result.exceptionDetails.exception?.description || r.result.exceptionDetails.text).split('\n')[0]}`;
  return r.result?.result?.value;
}
async function go(p) {
  const raw = new URL(BASE + p).pathname;
  const want = raw.length > 1 && raw.endsWith('/') ? raw.slice(0, -1) : raw;
  await send('Page.navigate', { url: BASE + p });
  // tunggu halaman TUJUAN selesai dimuat (bukan load event halaman sebelumnya)
  for (let t = 0; t < 15000; t += 100) {
    const ready = await ev(`(location.pathname.endsWith('/') && location.pathname.length > 1 ? location.pathname.slice(0, -1) : location.pathname) === ${JSON.stringify(want)} && document.readyState === 'complete'`);
    if (ready === true) break;
    await sleep(100);
  }
  await sleep(150);
}
// Keadaan halaman saat sebuah langkah gagal: alamat dan pesan yang sedang terlihat
const STATE = `(() => { const seen = [...document.querySelectorAll('.em-overlay,[id*=error],[id*=msg],[id$=-message],.alert,.comment-msg,.toast,#reg-success,#login-success')]
  .filter((e) => e.offsetParent && e.textContent.trim()).map((e) => '#' + e.id + ': ' + e.textContent.trim().slice(0, 120));
  return location.pathname + location.search + ' | ' + (seen.join(' ; ') || document.title); })()`;
let lastState = null;
async function until(expr, ms = 10000) {
  for (let t = 0; t < ms; t += 200) { if ((await ev(expr)) === true) return true; await sleep(200); }
  lastState = await ev(STATE);
  return false;
}
const js = (v) => JSON.stringify(v);
const fill = (sel, value) => ev(`(() => { const e = document.querySelector(${js(sel)}); e.value = ${js(value)}; e.dispatchEvent(new Event('input', { bubbles: true })); e.dispatchEvent(new Event('change', { bubbles: true })); return true; })()`);
const click = (sel) => ev(`(() => { document.querySelector(${js(sel)}).click(); return true; })()`);
const submit = (sel) => ev(`(() => { document.querySelector(${js(sel)}).requestSubmit(); return true; })()`);
const text = (sel) => ev(`document.querySelector(${js(sel)})?.textContent?.trim() ?? ''`);
const path_ = () => ev('location.pathname');
async function upload(sel) {
  const { result: { root } } = await send('DOM.getDocument', { depth: 0 });
  const { result: { nodeId } } = await send('DOM.querySelector', { nodeId: root.nodeId, selector: sel });
  await send('DOM.setFileInputFiles', { nodeId, files: [image] });
}
const api = (p, init) => fetch(BASE + '/api' + p, init);
const pageHas = async (p, needle) => { const r = await fetch(BASE + p); return { status: r.status, has: (await r.text()).includes(needle) }; };

// Semua galat tampil di modal tengah layar (lib/error-modal.ts)
const modalHas = (text, ms) => until(`(document.querySelector('.em-overlay')?.textContent || '').includes(${js(text)})`, ms);
const closeModal = () => ev(`(() => { document.querySelector('.em-overlay .em-btn')?.click(); return true; })()`);

async function eventually(path, needle, present = true, ms = 15000) {
  for (let t = 0; t < ms; t += 1000) {
    const r = await pageHas(path, needle);
    if (r.has === present) return true;
    await sleep(1000);
  }
  return false;
}

let pass = 0;
const failures = [];
function check(name, ok, info) {
  if (!ok && info === undefined && lastState) info = lastState;
  lastState = null;
  if (ok) pass++; else failures.push(`${name}${info === undefined ? '' : ' → ' + JSON.stringify(info).slice(0, 300)}`);
  console.log(`${ok ? '✓' : '✗'} ${name}${ok ? '' : '  ← ' + JSON.stringify(info ?? '').slice(0, 300)}`);
}

await send('Page.enable');
await send('Runtime.enable');
// Konfirmasi hapus memakai modal situs (bukan confirm() browser): setujui otomatis seperti dialog di atas.
// Modalnya sendiri diuji terpisah di bawah ("konfirmasi: ...").
await send('Page.addScriptToEvaluateOnNewDocument', {
  source: `new MutationObserver(() => { if (window.__keepConfirm) return; const ok = document.querySelector('[data-confirm-modal] .cm-ok'); if (ok) ok.click(); }).observe(document, { childList: true, subtree: true });`,
});
await send('DOM.enable');
await send('Emulation.setDeviceMetricsOverride', { width: 1300, height: 950, deviceScaleFactor: 1, mobile: false });

async function login(email, password) {
  await go('/login');
  await fill('#email', email);
  await fill('#password', password);
  await submit('#login-form');
  return until(`!location.pathname.startsWith('/login')`, 10000);
}
async function logout() {
  if (!(await until(`!!document.getElementById('logout-btn')`, 5000))) return false;
  await click('#logout-btn');
  return until(`location.pathname === '/'`);
}

let eventRow = '';
try {
  // ================= ADMIN =================
  check('login: password salah ditolak', await (async () => { await go('/login'); await fill('#email', ADMIN.email); await fill('#password', 'salah-sekali'); await submit('#login-form'); const ok = await modalHas('password salah') && (await ev(`getComputedStyle(document.getElementById('login-error')).display === 'none'`)) === true; await closeModal(); return ok; })());
  check('login admin lewat form', await login(ADMIN.email, ADMIN.password) && (await path_()).startsWith('/dashboard'));
  check('dashboard: angka statistik termuat', await until(`Number(document.getElementById('total-news').textContent.replace(/\\D/g, '')) > 0`));

  // --- tulis berita
  const title = `Berita Uji Form ${run}`;
  const slug = `berita-uji-form-${run}`;
  await go('/dashboard/news/create/');
  await until(`document.getElementById('category').options.length > 2`);
  await ev(`(() => { const t = document.getElementById('post-title'); t.textContent = ${js(title)}; t.dispatchEvent(new Event('input')); document.querySelector('.block-para').innerHTML = 'Paragraf pertama berita uji.'; return true; })()`);
  check('tulis: slug otomatis dari judul', (await ev(`document.getElementById('slug').value`)) === slug);
  await upload('#feat-file-input');
  check('tulis: unggah gambar utama', await until(`document.getElementById('image-url').value.includes('/uploads/')`));
  await fill('#category', 'Pendidikan');
  await fill('#tags', `uji${run}, Form Uji`);
  await fill('#author', 'Redaksi Uji');
  await click('#publish-btn');
  check('tulis: terbit lalu kembali ke daftar', await until(`location.pathname.startsWith('/dashboard/news') && !location.pathname.includes('create')`, 12000));
  const created = await (await api(`/news/slug/${slug}?track=0`)).json().catch(() => ({}));
  check('tulis: tersimpan dengan data yang diisi', created.title === title && created.category === 'Pendidikan' && created.author === 'Redaksi Uji' && /^\/uploads\//.test(created.imageUrl) && created.tags.includes(`uji${run}`), created);
  let p = await pageHas(`/berita/${slug}`, 'Paragraf pertama berita uji.');
  check('situs: berita baru langsung tampil', p.status === 200 && p.has, p);
  {
    const html = await (await fetch(BASE + `/berita/${slug}`)).text();
    const og = (html.match(/<meta property="og:image" content="([^"]*)"/) || [])[1] || '';
    check('situs: gambar pratinjau saat dibagikan (og:image) berupa alamat lengkap', og.startsWith('http') && og.includes('/bagikan.jpg?v='), og);
    const shared = await fetch(og);
    const jpg = Buffer.from(await shared.arrayBuffer());
    check('situs: gambar pratinjau berupa JPG ringan (syarat WhatsApp)', shared.status === 200 && shared.headers.get('content-type') === 'image/jpeg' && jpg[0] === 0xff && jpg[1] === 0xd8 && jpg.length < 300 * 1024, [shared.status, shared.headers.get('content-type'), jpg.length]);
    const home = await (await fetch(BASE + '/')).text();
    const logo = [...home.matchAll(/(?:src|href)="(\/logo\/[^"]+)"/g)].map((m) => m[1]);
    const bad = (await Promise.all([...new Set(logo)].map(async (u) => [u, (await fetch(BASE + u)).status]))).filter(([, s]) => s !== 200);
    check('situs: berkas logo & ikon tersedia', logo.length >= 3 && bad.length === 0, bad);
  }
  check('situs: muncul di beranda', (await pageHas('/', title)).has);
  check('situs: muncul di kategori Pendidikan', (await pageHas('/kategori/pendidikan', title)).has);
  await go(`/berita/${slug}`);
  check('situs: gambar utama termuat', await until(`(() => { const i = document.querySelector('.article-hero-img img'); return !!i && i.complete && i.naturalWidth > 0; })()`));
  check('berita: penulis & tanggal WIB tampil', (await ev(`document.querySelector('.byline-people')?.textContent.includes('Redaksi Uji') && /WIB/.test(document.querySelector('.byline-meta')?.textContent || '')`)) === true);
  check('berita: tombol bagikan berisi alamat halaman', (await ev(`(() => { const wa = document.querySelector('a[data-share="wa"]'); return !!wa && wa.href.startsWith('https://wa.me/') && wa.href.includes(encodeURIComponent(location.pathname)); })()`)) === true);
  check('berita: pesan WhatsApp berisi judul tebal dan tautan di akhir', (await ev(`(() => { const t = new URL(document.querySelector('.share-box a[data-share="wa"]').href).searchParams.get('text'); return t.startsWith('*' + document.querySelector('h1').textContent.trim() + '*') && t.endsWith(location.pathname); })()`)) === true);
  check('berita: tombol bagikan terbaca (warna tulisan beda dari latar)', (await ev(`(() => { const c = getComputedStyle(document.getElementById('copy-link')).color; return c !== getComputedStyle(document.querySelector('.share-box')).backgroundColor; })()`)) === true);
  await ev(`(() => { Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async (t) => { window.__copied = t; } } }); document.getElementById('copy-link').click(); return true; })()`);
  check('berita: Salin tautan menyalin alamat berita', await until(`String(window.__copied).endsWith(location.pathname) && document.getElementById('copy-link').textContent.includes('tersalin')`));
  check('berita: Kirim foto tidak tampil di komputer', (await ev(`document.getElementById('share-photo').hidden`)) === true);
  {
    // HP: menu bagikan terbuka dengan foto terlampir dan teksnya
    const stub = await send('Page.addScriptToEvaluateOnNewDocument', { source: `navigator.canShare = () => true; navigator.share = async (d) => { window.__shared = { name: d.files[0].name, type: d.files[0].type, size: d.files[0].size, text: d.text }; };` });
    await send('Emulation.setDeviceMetricsOverride', { width: 390, height: 844, deviceScaleFactor: 1, mobile: true });
    await send('Emulation.setTouchEmulationEnabled', { enabled: true });
    await go(`/berita/${slug}`);
    check('berita (HP): tombol Kirim foto tampil', await until(`document.getElementById('share-photo').hidden === false`));
    await click('#share-photo');
    check('berita (HP): foto JPG dan teks ikut terkirim', await until(`window.__shared?.type === 'image/jpeg' && window.__shared.size > 1000 && window.__shared.text.endsWith(location.pathname)`), await ev('window.__shared'));
    await send('Page.removeScriptToEvaluateOnNewDocument', { identifier: stub.result.identifier });
    await send('Emulation.setTouchEmulationEnabled', { enabled: false });
    await send('Emulation.setDeviceMetricsOverride', { width: 1300, height: 950, deviceScaleFactor: 1, mobile: false });
    await go(`/berita/${slug}`);
  }
  check('berita: Berita Terkait tampil', (await ev(`document.querySelectorAll('.related-card').length`)) > 0);

  // --- Asisten penulisan: skor keterbacaan & perkiraan pembaca
  {
    await go('/dashboard/news/create/');
    const longSentence = 'Dalam rangka meningkatkan kualitas pendidikan karakter yang berkesinambungan di seluruh satuan pendidikan dinas pendidikan kabupaten bersama para pemangku kepentingan menyelenggarakan rangkaian kegiatan pelatihan pengembangan profesionalitas guru yang diikuti ratusan peserta dari berbagai kecamatan.';
    const para = `Dinas pendidikan menggelar pelatihan guru di Purbalingga. Kegiatan berlangsung tiga hari. ${longSentence} Peserta mendapat sertifikat. Kepala dinas membuka acara secara langsung.`;
    await ev(`(() => { const t = document.getElementById('post-title'); t.textContent = 'Pelatihan Guru Uji Keterbacaan ${run}'; t.dispatchEvent(new Event('input')); const b = document.querySelector('.block-para'); b.innerHTML = ${js(para.repeat(3))}; b.dispatchEvent(new Event('input', { bubbles: true })); return true; })()`);
    check('asisten: skor keterbacaan tampil', await until(`!document.getElementById('wa-read-group').hidden && /^\\d+$/.test(document.getElementById('wa-read-score').textContent) && document.getElementById('wa-read-level').textContent.length > 0`, 12000));
    check('asisten: kalimat terpanjang ditunjukkan & bisa dituju', (await ev(`(() => { const b = document.querySelector('#wa-read-long-list button'); if (!b || document.getElementById('wa-read-long').hidden) return false; b.click(); return !!document.querySelector('.block-para.wa-flash'); })()`)) === true);
    check('asisten: perkiraan pembaca tampil', (await ev(`!document.getElementById('wa-fc-group').hidden && document.getElementById('wa-fc-range').textContent.length > 0 && document.getElementById('wa-fc-basis').textContent.length > 0`)) === true);
  }

  // --- Ikuti perkembangan: linimasa peristiwa (kasus Bank Mantap diberitakan berhari-hari)
  await go('/berita/polisi-blokir-aset-eks-pegawai-bank-mantap-purwokerto');
  check('berita: linimasa "Ikuti Perkembangan" tampil, berita ini ditandai', (await ev(`(() => { const s = document.getElementById('story-timeline'); if (!s) return false; const li = s.querySelectorAll('.story-list li'); const cur = s.querySelectorAll('.story-list li.is-current'); return li.length >= 3 && cur.length === 1 && !cur[0].querySelector('a') && s.querySelectorAll('.story-list a').length === li.length - 1; })()`)) === true);
  check('berita: linimasa urut tanggal', (await ev(`(() => { const t = [...document.querySelectorAll('#story-timeline time')].map((x) => Date.parse(x.getAttribute('datetime'))); return t.length >= 3 && t.every((v, i) => i === 0 || v >= t[i - 1]); })()`)) === true);

  // --- Baca selanjutnya: satu kartu sesudah isi berita, melewati berita yang sudah dibaca
  {
    const storyPath = '/berita/polisi-blokir-aset-eks-pegawai-bank-mantap-purwokerto';
    const info = await ev(`(() => { const s = document.getElementById('next-read'); if (!s) return null; const items = JSON.parse(s.dataset.items || '[]'); const a = s.querySelector('a.next-read-card'); return { after: s.previousElementSibling?.id, reco: s.dataset.reco, href: a?.getAttribute('href'), title: s.querySelector('.next-read-title')?.textContent, reason: s.querySelector('.next-read-reason')?.textContent, items }; })()`);
    check('baca selanjutnya: kartu tampil tepat sesudah isi berita, berisi alasan', !!info && info.after === 'article-content' && info.reco === 'next' && info.items.length >= 2 && info.href === `/berita/${info.items[0].slug}` && !!info.title && !!info.reason, info);
    if (info?.items?.length >= 2) {
      // tandai calon pertama sudah dibaca → kartu menunjuk calon berikutnya
      const readId = info.items[0].id;
      await ev(`(() => { const h = JSON.parse(localStorage.getItem('readHistory') || '[]'); localStorage.setItem('readHistory', JSON.stringify([{ id: ${readId}, t: Date.now(), q: 0.9 }, ...h])); window.__halamanLama = 1; return true; })()`);
      // alamatnya sama → tunggu sampai dokumen benar-benar baru (go() hanya membandingkan alamat)
      await go(storyPath);
      await until(`!window.__halamanLama && document.readyState === 'complete' && !!document.getElementById('next-read')?.dataset.pick`, 10000);
      // daftar calon bisa berubah bila indeks rekomendasi baru dibangun ulang → bandingkan dengan daftar halaman baru
      const got = await ev(`(() => { const s = document.getElementById('next-read'); const items = JSON.parse(s.dataset.items || '[]'); const read = new Set(JSON.parse(localStorage.getItem('readHistory') || '[]').map((e) => e.id)); const want = items.find((n) => !read.has(n.id)); return { href: s.querySelector('a.next-read-card')?.getAttribute('href'), title: s.querySelector('.next-read-title')?.textContent, want }; })()`);
      check('baca selanjutnya: berita yang sudah dibaca dilewati', !!got?.want && got.href === `/berita/${got.want.slug}` && got.title === got.want.title && got.href !== `/berita/${info.items[0].slug}`, got);
      await ev(`localStorage.removeItem('readHistory')`);
    }
  }

  // --- Saran pencarian saat mengetik (halaman Cari & kolom cari di navbar)
  {
    const type = (sel, value) => ev(`(() => { const e = document.querySelector(${js(sel)}); e.focus(); e.value = ${js(value)}; e.dispatchEvent(new Event('input', { bubbles: true })); return true; })()`);
    const key = (sel, k) => ev(`(() => { document.querySelector(${js(sel)}).dispatchEvent(new KeyboardEvent('keydown', { key: ${js(k)}, bubbles: true, cancelable: true })); return true; })()`);
    const box = `[...document.querySelectorAll('.ss-box')].find((b) => !b.hidden)`;
    await go('/cari');
    await type('#searchQuery', 'pendi');
    check('cari: saran muncul saat mengetik', await until(`(() => { const b = ${box}; return !!b && [...b.querySelectorAll('.ss-query')].some((o) => o.textContent.includes('pendidikan')) && b.querySelectorAll('.ss-article a[href^="/berita/"]').length > 0; })()`, 8000));
    check('cari: kotak saran terhubung ke kolom (aksesibilitas)', (await ev(`(() => { const i = document.getElementById('searchQuery'); return i.getAttribute('role') === 'combobox' && i.getAttribute('aria-expanded') === 'true' && !!document.getElementById(i.getAttribute('aria-controls')); })()`)) === true);
    await key('#searchQuery', 'ArrowDown');
    check('cari: panah bawah memilih saran pertama', (await ev(`(() => { const i = document.getElementById('searchQuery'); const id = i.getAttribute('aria-activedescendant'); return !!id && document.getElementById(id)?.getAttribute('aria-selected') === 'true'; })()`)) === true);
    const picked = await ev(`document.getElementById(document.getElementById('searchQuery').getAttribute('aria-activedescendant')).querySelector('.ss-q')?.textContent || ''`);
    await key('#searchQuery', 'Enter');
    check('cari: Enter membuka hasil untuk saran yang dipilih', !!picked && (await until(`location.pathname === '/cari' && new URLSearchParams(location.search).get('q') === ${js(picked)}`, 8000)), picked);
    await until(`document.readyState === 'complete'`);
    await type('#searchQuery', 'pendidkan');
    check('cari: salah ketik → "Maksud Anda"', await until(`(() => { const b = ${box}; return !!b && (b.querySelector('.ss-fix-text')?.textContent || '') === 'pendidikan'; })()`, 8000));
    await key('#searchQuery', 'Escape');
    check('cari: Esc menutup saran', (await ev(`!(${box}) && document.getElementById('searchQuery').getAttribute('aria-expanded') === 'false'`)) === true);
    await go('/');
    await click('#searchToggle');
    await type('#searchInput', 'unsoed ka');
    check('navbar: saran pencarian juga di kolom cari atas', await until(`(() => { const b = ${box}; return !!b && [...b.querySelectorAll('.ss-q')].some((o) => o.textContent.startsWith('unsoed ka')); })()`, 8000));
    await key('#searchInput', 'Escape');
  }

  // --- Pilihan untuk Anda dari riwayat baca di perangkat ini + laporan kualitas baca
  {
    const visits = () => ev(`fetch('/api/admin/ai', { credentials: 'include' }).then((r) => r.json()).then((d) => d.engagement?.visits || 0).catch(() => -1)`);
    const before = await visits();
    await ev(`localStorage.removeItem('readHistory')`);
    await go('/berita/unsoed-perkuat-sinergi-dengan-alumni-untuk-pengembangan-berkelanjutan');
    check('berita: Inti berita (2–3 poin) tampil di atas isi', (await ev(`(() => { const box = document.getElementById('key-points'); const n = box?.querySelectorAll('li').length || 0; return n >= 2 && n <= 3 && box.nextElementSibling?.id === 'article-content'; })()`)) === true);
    await ev(`scrollTo(0, document.body.scrollHeight)`);
    const next = await ev(`document.querySelector('.related-card')?.getAttribute('href') || ''`);
    await go(next || `/berita/${slug}`); // pindah halaman → laporan kualitas baca halaman sebelumnya terkirim
    check('riwayat baca: tersimpan di perangkat (2 berita)', (await ev(`JSON.parse(localStorage.getItem('readHistory') || '[]').length`)) === 2);
    await go('/');
    check('beranda: Pilihan untuk Anda tampil dari riwayat baca', await until(`!document.getElementById('for-you').hidden && document.querySelectorAll('#for-you-grid a').length >= 3`, 10000));
    let after = before;
    for (let t = 0; t < 10 && after <= before; t++) {
      after = await visits();
      if (after <= before) await new Promise((r) => setTimeout(r, 1000));
    }
    check('kualitas baca: terkirim saat meninggalkan halaman', after > before, { before, after });
  }

  // --- Uji A/B judul: varian judul tampil di kartu beranda, klik tercatat, hasil terlihat di editor
  {
    const alt = `Judul Alternatif Uji ${run}`;
    const put = (body) => ev(`fetch('/api/news/${created.ID}', { method: 'PUT', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: ${js(JSON.stringify(body))} }).then((r) => r.status)`);
    check('uji judul: judul alternatif disimpan', (await put({ altTitle: alt })) === 200);
    await go('/');
    // paksa varian 1 (judul alternatif) untuk sesi ini; daftar uji diambil ulang
    await ev(`(() => { sessionStorage.setItem('hv:${created.ID}', '1'); sessionStorage.removeItem('hl:active'); return true; })()`);
    await go('/');
    check('uji judul: kartu beranda menampilkan judul alternatif', await until(`[...document.querySelectorAll('a[data-hid="${created.ID}"]')].some((a) => a.dataset.hv === '1' && a.textContent.includes(${js(alt)}))`, 8000));
    check('uji judul: judul utama tidak tampil lagi di kartu yang diuji', (await ev(`[...document.querySelectorAll('a[data-hid="${created.ID}"]')].every((a) => !a.textContent.includes(${js(title)}))`)) === true);
    await ev(`document.querySelector('a[data-hid="${created.ID}"]').click()`);
    await until(`location.pathname === '/berita/${slug}'`, 8000);
    check('uji judul: halaman berita tetap memakai judul utama', (await text('.article-title')) === title);
    let clicks = 0;
    for (let t = 0; t < 10 && clicks < 1; t++) {
      clicks = await ev(`fetch('/api/news/${created.ID}/headline', { credentials: 'include' }).then((r) => r.json()).then((d) => d.experiment?.variants?.[1]?.clicks || 0)`);
      if (clicks < 1) await sleep(500);
    }
    check('uji judul: klik varian tercatat', clicks >= 1, clicks);
    await go(`/dashboard/news/edit?id=${created.ID}`);
    check('uji judul: editor menampilkan judul alternatif & hasil uji', await until(`document.getElementById('alt-title')?.value === ${js(alt)} && !document.getElementById('hl-result').hidden && document.querySelectorAll('#hl-rows tr').length === 2`, 10000));
    check('uji judul: dihentikan', (await put({ altTitle: '' })) === 200);
  }

  // --- sunting berita
  await go(`/dashboard/news/edit?id=${created.ID}`);
  check('sunting: isi berita termuat', await until(`document.getElementById('post-title').textContent === ${js(title)} && document.querySelectorAll('.gb-block').length > 0`));
  await ev(`(() => { const t = document.getElementById('post-title'); t.textContent = ${js(title + ' Diubah')}; t.dispatchEvent(new Event('input')); document.querySelector('.block-para').innerHTML = 'Paragraf hasil sunting.'; return true; })()`);
  await click('#publish-btn');
  check('sunting: tersimpan', await until(`location.pathname.startsWith('/dashboard/news') && !location.pathname.includes('edit')`, 12000));
  p = await pageHas(`/berita/${slug}`, 'Paragraf hasil sunting.');
  check('situs: hasil sunting langsung tampil, alamat tetap', p.status === 200 && p.has && (await pageHas(`/berita/${slug}`, title + ' Diubah')).has, p);
  // --- riwayat versi: perubahan isi terlihat
  await go(`/dashboard/news/edit?id=${created.ID}`);
  check('versi: daftar versi tampil (2 versi)', await until(`document.querySelectorAll('#version-list li .version-actions').length === 2`));
  await ev(`document.querySelector('#version-list .version-actions button').click()`);
  check('versi: perbedaan isi ditandai', await until(`!document.getElementById('diff-modal').hidden && [...document.querySelectorAll('#diff-body ins')].some((e) => e.textContent.includes('sunting')) && [...document.querySelectorAll('#diff-body del')].some((e) => e.textContent.includes('pertama'))`));
  check('versi: perubahan judul ditampilkan', (await ev(`document.getElementById('diff-meta').textContent.includes('Judul')`)) === true);
  await click('#diff-close');
  // --- jadwal terbit lewat isian di editor
  await ev(`(() => { const i = document.getElementById('publish-at'); i.value = new Date(Date.now() + 86400000).toLocaleString('sv-SE', { timeZone: 'Asia/Jakarta' }).replace(' ', 'T').slice(0, 16); i.dispatchEvent(new Event('input')); return true; })()`);
  check('jadwal: tombol berubah menjadi Jadwalkan', (await text('#publish-btn')) === 'Jadwalkan');
  await click('#publish-btn');
  check('jadwal: berita terjadwal & hilang dari situs', await until(`location.pathname.startsWith('/dashboard/news') && !location.pathname.includes('edit')`, 12000) && (await pageHas(`/berita/${slug}`, 'x')).status === 404);
  await go('/dashboard/news/?status=scheduled');
  check('daftar berita: status Terjadwal', await until(`[...document.querySelectorAll('.news-row')].some((r) => r.textContent.includes(${js(title + ' Diubah')}) && r.textContent.includes('Terjadwal'))`));
  await go(`/dashboard/news/edit?id=${created.ID}`);
  check('jadwal: isian jadwal terisi saat dibuka lagi', await until(`document.getElementById('publish-at').value !== '' && document.getElementById('publish-btn').textContent === 'Jadwalkan'`));
  await ev(`(() => { const i = document.getElementById('publish-at'); i.value = ''; i.dispatchEvent(new Event('input')); return true; })()`);
  await click('#publish-btn');
  check('jadwal: dikosongkan → terbit sekarang', await until(`location.pathname.startsWith('/dashboard/news') && !location.pathname.includes('edit')`, 12000) && (await pageHas(`/berita/${slug}`, 'Paragraf hasil sunting.')).status === 200);

  // --- kategori
  await go('/dashboard/categories/');
  await until(`document.querySelectorAll('#cat-rows .btn-edit').length > 0`);
  await click('#btn-add-category');
  await fill('#cat-name', `Kategori Uji ${run}`);
  await submit('#category-form');
  check('kategori: tambah', await until(`[...document.querySelectorAll('.category-name')].some((e) => e.textContent === ${js(`Kategori Uji ${run}`)})`));
  check('kategori: slug otomatis', (await pageHas(`/kategori/kategori-uji-${run}`, `Kategori Uji ${run}`)).status === 200);
  await ev(`[...document.querySelectorAll('#cat-rows tr')].find((r) => r.textContent.includes(${js(`Kategori Uji ${run}`)})).querySelector('.btn-edit').click()`);
  await fill('#cat-name', `Kategori Ganti ${run}`);
  await fill('#cat-slug', `kategori-ganti-${run}`);
  await submit('#category-form');
  check('kategori: ubah', await until(`[...document.querySelectorAll('.category-name')].some((e) => e.textContent === ${js(`Kategori Ganti ${run}`)})`));
  // konfirmasi hapus: modal situs, bukan dialog browser; Batal tidak menghapus
  const catRow = `[...document.querySelectorAll('#cat-rows tr')].find((r) => r.textContent.includes(${js(`Kategori Ganti ${run}`)}))`;
  await ev(`window.__keepConfirm = true; ${catRow}.querySelector('.btn-delete').click()`);
  check('konfirmasi: modal situs tampil (bukan dialog browser)', await until(`!!document.querySelector('[data-confirm-modal] .cm-ok')`) && nativeDialogs.length === 0, nativeDialogs);
  check('konfirmasi: menyebut nama yang dihapus', (await text('[data-confirm-modal] .cm-subject')).includes(`Kategori Ganti ${run}`));
  await click('[data-confirm-modal] .cm-cancel');
  check('konfirmasi: Batal → modal tertutup, kategori tetap ada', await until(`!document.querySelector('[data-confirm-modal]')`) && (await ev(`!!${catRow}`)) === true);
  await ev(`window.__keepConfirm = false; ${catRow}.querySelector('.btn-delete').click()`);
  check('kategori: hapus', await until(`![...document.querySelectorAll('.category-name')].some((e) => e.textContent.includes(${js(run)}))`));

  // --- poster
  await go('/dashboard/banners/');
  await until(`!document.querySelector('#banner-rows')?.textContent.includes('Memuat')`);
  await click('#btn-add-banner');
  await upload('#file-input');
  check('poster: unggah foto', await until(`document.getElementById('preview-img').src.includes('/uploads/')`));
  await fill('#banner-title', `Poster Uji ${run}`);
  await fill('#banner-target-url', 'https://contoh.id/acara');
  await submit('#banner-form');
  const bannerRow = `[...document.querySelectorAll('#banner-rows tr')].find((r) => r.textContent.includes(${js(`Poster Uji ${run}`)}))`;
  check('poster: simpan', await until(`!!${bannerRow} && ${bannerRow}.textContent.includes('Aktif di Beranda')`));
  await ev(`${bannerRow}.querySelector('.btn-toggle').click()`);
  check('poster: nonaktifkan', await until(`${bannerRow}?.textContent.includes('Nonaktif')`));
  await ev(`${bannerRow}.querySelector('.btn-delete').click()`);
  check('poster: hapus', await until(`!${bannerRow}`));

  // --- pengaturan situs
  await go('/dashboard/settings/');
  await until(`document.getElementById('site_description') !== null`);
  await sleep(500);
  await fill('#site_description', `Deskripsi situs uji ${run}`);
  await fill('#contact_email', 'redaksi@contoh.id');
  await fill('#instagram_url', 'https://instagram.com/uji');
  await submit('#settings-form');
  check('pengaturan: simpan', await until(`!document.getElementById('settings-ok').hidden`));
  check('situs: deskripsi & kontak di footer', await eventually('/', `Deskripsi situs uji ${run}`) && (await pageHas('/', 'redaksi@contoh.id')).has && (await pageHas('/', 'https://instagram.com/uji')).has);
  await fill('#instagram_url', 'bukan tautan');
  await submit('#settings-form');
  check('pengaturan: tautan salah ditolak', (await ev(`document.getElementById('instagram_url').validity.valid`)) === false || await modalHas('https'));
  await closeModal();

  // --- halaman informasi
  await go('/dashboard/pages/');
  await until(`!document.getElementById('page-rows').textContent.includes('Memuat')`);
  await click('#btn-add-page');
  await fill('#pg-title', `Tentang Kami ${run}`);
  await fill('#pg-order', '1');
  await fill('#pg-content', `Paragraf pertama halaman.\n\n## Redaksi\nEmail: redaksi@contoh.id\n<script>window.__xss=1</script>`);
  await submit('#page-form');
  const pageSlug = `tentang-kami-${run}`;
  check('halaman: simpan', await until(`[...document.querySelectorAll('#page-rows tr')].some((r) => r.dataset.title === ${js(`Tentang Kami ${run}`)})`));
  p = await pageHas(`/halaman/${pageSlug}`, 'Paragraf pertama halaman.');
  check('situs: halaman informasi tampil', p.status === 200 && p.has, p);
  check('situs: halaman di bar atas & footer', await eventually('/', `href="/halaman/${pageSlug}"`));
  await go(`/halaman/${pageSlug}`);
  check('situs: isi halaman aman (script tidak jalan) & tautan email', (await ev(`window.__xss === undefined && !!document.querySelector('.info-content a[href="mailto:redaksi@contoh.id"]') && !!document.querySelector('.info-content h2')`)) === true);

  // --- poster di posisi tengah beranda
  await go('/dashboard/banners/');
  await until(`!document.querySelector('#banner-rows')?.textContent.includes('Memuat')`);
  await click('#btn-add-banner');
  await upload('#file-input');
  await until(`document.getElementById('preview-img').src.includes('/uploads/')`);
  await fill('#banner-title', `Poster Tengah ${run}`);
  await fill('#banner-placement', 'tengah');
  await submit('#banner-form');
  check('poster: simpan di posisi tengah', await until(`[...document.querySelectorAll('#banner-rows tr')].some((r) => r.textContent.includes(${js(`Poster Tengah ${run}`)}))`));
  check('poster: angka tayang 30 hari tampil', (await ev(`[...document.querySelectorAll('#banner-rows .poster-stat')].some((e) => e.textContent.includes('30 hari'))`)) === true);
  check('laporan iklan: tabel bulan ini termuat', await until(`!document.getElementById('report-rows').textContent.includes('Memuat')`) && /^\d{4}-\d{2}$/.test(await ev(`document.getElementById('report-month').value`)));
  const posterRow = `[...document.querySelectorAll('#banner-rows tr')].find((r) => r.textContent.includes(${js(`Poster Tengah ${run}`)}))`;
  await ev(`${posterRow}.querySelector('.btn-edit').click()`);
  check('poster: form ubah terisi', await until(`document.getElementById('banner-modal-title').textContent === 'Ubah Poster' && document.getElementById('banner-title').value === ${js(`Poster Tengah ${run}`)} && document.getElementById('preview-img').src.includes('/uploads/')`));
  check('poster: tanpa tautan ditandai di daftar', (await ev(`${posterRow}.querySelector('.no-link')?.textContent.includes('Belum ada tautan')`)) === true);
  await fill('#banner-target-url', 'contoh.id/iklan-uji'); // tanpa https:// → dilengkapi otomatis
  await submit('#banner-form');
  check('poster: tautan ditambahkan lewat Ubah', await until(`!document.getElementById('banner-modal').classList.contains('active') && ${posterRow}?.querySelector('.poster-link')?.href === 'https://contoh.id/iklan-uji'`) && await eventually('/', 'href="https://contoh.id/iklan-uji"'));
  check('situs: poster tampil di beranda', await eventually('/', `title="Poster Tengah ${run}"`));
  const middleRow = `[...document.querySelectorAll('#banner-rows tr')].find((r) => r.textContent.includes(${js(`Poster Tengah ${run}`)}))`;
  await ev(`(() => { const s = ${middleRow}.querySelector('.placement-select'); s.value = 'header'; s.dispatchEvent(new Event('change')); return true; })()`);
  check('poster: pindah ke header', await eventually('/kategori/semua', `title="Poster Tengah ${run}"`));
  await ev(`(() => { const s = ${middleRow}.querySelector('.placement-select'); s.value = 'konten'; s.dispatchEvent(new Event('change')); return true; })()`);
  check('poster: pindah ke dalam isi berita', await eventually(`/berita/${slug}`, 'class="content-ad"') && (await pageHas(`/berita/${slug}`, `alt="Poster Tengah ${run}"`)).has);
  await ev(`${middleRow}.querySelector('.btn-delete').click()`);
  check('poster: hapus → hilang dari situs', await until(`!${middleRow}`) && await eventually('/', `title="Poster Tengah ${run}"`, false));

  // --- kategori ke menu navigasi & topik pilihan
  await go('/dashboard/categories/');
  await until(`document.querySelectorAll('#cat-rows .btn-edit').length > 0`);
  await click('#btn-add-category');
  await fill('#cat-name', `Menu Uji ${run}`);
  await fill('#cat-menu', '1');
  await ev(`document.getElementById('cat-topic').checked = true`);
  await submit('#category-form');
  check('kategori: tambah ke menu', await until(`[...document.querySelectorAll('.category-name')].some((e) => e.textContent === ${js(`Menu Uji ${run}`)})`));
  check('situs: kategori muncul di menu navigasi', await eventually('/', `<a href="/kategori/menu-uji-${run}"`));
  check('situs: kategori muncul di Topik Pilihan', (await pageHas('/', `topic-card`)).has && (await pageHas('/', `Menu Uji ${run}</strong>`)).has);
  await ev(`[...document.querySelectorAll('#cat-rows tr')].find((r) => r.textContent.includes(${js(`Menu Uji ${run}`)})).querySelector('.btn-delete').click()`);
  check('kategori: hapus → hilang dari menu', await eventually('/', `/kategori/menu-uji-${run}"`, false));

  // --- event berbayar
  await go('/dashboard/events/');
  await until(`!document.getElementById('event-rows').textContent.includes('Memuat')`);
  await fill('#bank-name', 'BCA');
  await fill('#bank-number', `77${run}`);
  await fill('#bank-holder', 'Edukator Uji');
  await submit('#bank-form');
  check('rekening: tambah', await until(`document.getElementById('bank-rows').textContent.includes(${js(`77${run}`)})`));
  await click('#btn-add-event');
  await fill('#ev-title', `Webinar Uji ${run}`);
  await fill('#ev-venue', 'Zoom Meeting');
  await fill('#ev-start', '2031-02-01T09:00');
  await fill('#ev-end', '2031-02-01T11:00');
  await fill('#ev-price', '15000');
  await fill('#ev-desc', 'Baris satu acara.\nBaris dua acara.');
  await upload('#ev-image-file');
  check('event: unggah gambar', await until(`document.getElementById('ev-image').value.includes('/uploads/')`));
  await click('#add-speaker');
  await ev(`(() => { const r = document.querySelector('#speaker-list .repeat-row'); r.querySelector('.sp-name').value = 'Dr. Pemateri Uji'; r.querySelector('.sp-role').value = 'Dosen'; return true; })()`);
  await ev(`(() => { [...document.querySelectorAll('#bank-checks input')].forEach((b) => { if (b.parentElement.textContent.includes(${js(`77${run}`)})) b.checked = true; }); return true; })()`);
  await submit('#event-form');
  eventRow = `[...document.querySelectorAll('#event-rows tr')].find((r) => r.dataset.title === ${js(`Webinar Uji ${run}`)})`;
  check('event: simpan', await until(`!!${eventRow}`));
  const eventSlug = `webinar-uji-${run}`;
  p = await pageHas(`/event/${eventSlug}`, 'Dr. Pemateri Uji');
  check('situs: event tampil dengan pemateri', p.status === 200 && p.has, p);
  check('situs: jam event WIB benar', (await pageHas(`/event/${eventSlug}`, '09.00')).has || (await pageHas(`/event/${eventSlug}`, '09:00')).has);
  check('situs: event di daftar Event & Webinar', (await pageHas('/event', `Webinar Uji ${run}`)).has);
  check('situs: event di Agenda beranda', await eventually('/', `Webinar Uji ${run}`));
  await ev(`${eventRow}.querySelector('.ev-edit').click()`);
  check('event: form ubah terisi (WIB)', await until(`document.getElementById('ev-title').value === ${js(`Webinar Uji ${run}`)} && document.getElementById('ev-start').value === '2031-02-01T09:00' && document.querySelectorAll('#speaker-list .repeat-row').length === 1`));
  await fill('#ev-venue', 'Zoom Meeting (diubah)');
  await submit('#event-form');
  check('event: ubah', await until(`!document.getElementById('event-modal').classList.contains('active')`) && (await pageHas(`/event/${eventSlug}`, 'Zoom Meeting (diubah)')).has);

  // --- newsletter & pencarian
  await go('/');
  const menuOpen = `getComputedStyle(document.getElementById('accountMenu')).visibility === 'visible'`;
  check('header: sudah masuk → avatar menggantikan tombol Masuk', await until(`!document.getElementById('account').hidden && document.getElementById('authBtn').hidden && !!document.querySelector('#accountBtn svg, #accountBtn img')`));
  check('header: menu akun tertutup di awal', (await ev(menuOpen)) === false);
  await click('#accountBtn');
  check('header: klik avatar → nama, Dashboard, dan Keluar', await until(`${menuOpen} && document.getElementById('accountEmail').textContent === ${js(ADMIN.email)} && !document.getElementById('accountDashboard').hidden && document.getElementById('accountLogout').getBoundingClientRect().height >= 44`));
  await ev(`document.getElementById('accountBtn').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))`);
  check('header: Esc menutup menu akun', await until(`!(${menuOpen})`));
  await click('#accountBtn');
  await until(menuOpen);
  await ev(`document.querySelector('main, footer').click()`);
  check('header: klik di luar menutup menu akun', await until(`!(${menuOpen})`));
  for (const width of [320, 390, 768, 1024, 1300]) {
    await send('Emulation.setDeviceMetricsOverride', { width, height: 800, deviceScaleFactor: 1, mobile: width < 700 });
    await go('/');
    await until(`!document.getElementById('account').hidden`);
    await click('#accountBtn');
    await until(menuOpen);
    const bad = await ev(`(() => { const w = document.documentElement.clientWidth, out = [];
      const box = (s) => document.querySelector(s).getBoundingClientRect();
      const m = box('#accountMenu'); if (m.left < 0 || m.right > w) out.push('menu keluar layar');
      const sizes = [...document.querySelectorAll('.header-actions .round, #mobileMenu')].filter((b) => b.offsetParent).map((b) => Math.round(b.getBoundingClientRect().width) + 'x' + Math.round(b.getBoundingClientRect().height));
      if (new Set(sizes).size !== 1) out.push('ukuran tombol beda: ' + sizes);
      if ([...document.querySelectorAll('.header-actions .round, #mobileMenu')].some((b) => b.offsetParent && [...b.querySelectorAll('svg')].filter((i) => i.getBoundingClientRect().width).length > 1)) out.push('ikon dobel');
      if (box('.brand img').width < 100) out.push('logo terlalu kecil');
      if (box('.brand img').right > box('.header-actions').left) out.push('logo menimpa tombol');
      if (w > 980 && document.querySelector('.nav-inner').scrollWidth > document.querySelector('.nav-inner').clientWidth + 1) out.push('menu utama terpotong');
      return out; })()`);
    check(`header ${width}px: proporsional & menu akun muat`, Array.isArray(bad) && bad.length === 0, bad);
  }
  await send('Emulation.setDeviceMetricsOverride', { width: 1300, height: 950, deviceScaleFactor: 1, mobile: false });
  await go('/');
  await fill('#emailInput', 'a@b');
  await submit('#newsletterForm');
  check('newsletter: email tidak valid ditolak (modal)', await until(`document.getElementById('newsletterMessage').textContent.includes('tidak valid')`) && await modalHas('tidak valid'));
  await closeModal();
  const subscriber = `pembaca-${run}@contoh.id`;
  await fill('#emailInput', subscriber);
  await submit('#newsletterForm');
  check('newsletter: daftar', await until(`document.getElementById('newsletterMessage').textContent.includes('Terima kasih')`));
  await go('/newsletter/konfirmasi?token=tautan-palsu');
  check('newsletter: tautan konfirmasi palsu dijelaskan', await until(`document.getElementById('nl-title').textContent === 'Tautan tidak berlaku'`));
  await go('/');
  await click('#searchToggle');
  await fill('#searchInput', `Uji Form ${run}`);
  await ev(`document.getElementById('searchInput').form.requestSubmit()`);
  check('pencarian: menemukan berita baru', await until(`location.pathname.startsWith('/cari') && [...document.querySelectorAll('#searchResults .card-title')].some((e) => e.textContent.includes(${js(run)}))`));
  await go(`/cari?tag=uji${run}`);
  check('pencarian tag', await until(`document.querySelectorAll('#searchResults .news-card').length === 1`));

  await go('/dashboard/');
  check('dashboard: pelanggan newsletter tercatat', await until(`Number(document.getElementById('subscribers').textContent) >= 1`));
  check('dashboard: daftar pelanggan memuat email', (await ev(`fetch('/api/admin/newsletter', { credentials: 'include' }).then((r) => r.json()).then((l) => l.some((x) => x.email === ${js(subscriber)}))`)) === true);
  // --- akun redaksi (penulis)
  const writer = { name: `Penulis Uji ${run}`, email: `penulis-${run}@contoh.id`, password: 'rahasia-penulis-1' };
  await go('/dashboard/users/');
  await until(`!document.getElementById('user-rows').textContent.includes('Memuat')`);
  await click('#btn-add-user');
  await fill('#u-name', writer.name);
  await fill('#u-email', writer.email);
  await fill('#u-role', 'penulis');
  await fill('#u-password', writer.password);
  await submit('#user-form');
  // daftar staf urut nama, 50 per halaman: cari akunnya agar tetap terlihat meski akun sudah banyak
  await fill('#user-search', writer.email);
  const writerRow = `[...document.querySelectorAll('#user-rows tr')].find((r) => r.dataset.email === ${js(writer.email)})`;
  check('akun redaksi: tambah penulis', await until(`!!${writerRow} && ${writerRow}.textContent.includes('Penulis')`));

  // --- video
  await go('/dashboard/videos/');
  await until(`!document.getElementById('video-rows').textContent.includes('Memuat')`);
  await click('#btn-add-video');
  await fill('#v-url', 'https://www.youtube.com/watch?v=aqz-KE-bpKQ');
  check('video: pratinjau gambar dari alamat', await until(`!document.getElementById('v-preview').hidden && document.getElementById('v-preview').src.includes('aqz-KE-bpKQ')`));
  await fill('#v-title', `EnhaPodcast Uji ${run}`);
  await fill('#v-desc', `Keterangan video ${run}`);
  await submit('#video-form');
  const videoRow = `[...document.querySelectorAll('#video-rows tr')].find((r) => r.dataset.title === ${js(`EnhaPodcast Uji ${run}`)})`;
  check('video: simpan', await until(`!!${videoRow}`));
  await fill('#video_section_title', `EnhaPodcast ${run}`);
  await submit('#video-settings');
  check('video: judul kolom tersimpan', await until(`!document.getElementById('vs-ok').hidden`));
  check('situs: kolom video di beranda', await eventually('/', `data-play="aqz-KE-bpKQ"`) && await eventually('/', `EnhaPodcast ${run}`));
  check('situs: menu Video & halaman /video', (await pageHas('/', 'href="/video"')).has && (await pageHas('/video', `EnhaPodcast Uji ${run}`)).has);
  check('situs: keterangan video tidak tampil di beranda maupun /video', !(await pageHas('/video', `Keterangan video ${run}`)).has && !(await pageHas('/', `Keterangan video ${run}`)).has);
  await go('/');
  await ev(`document.querySelector('[data-play]').click()`);
  check('situs: klik video memutar YouTube', await until(`!!document.querySelector('.video-player iframe[src*="youtube-nocookie.com/embed/aqz-KE-bpKQ"]')`));
  await go('/dashboard/'); // logout lewat tombol di dashboard

  check('logout admin', await logout());
  await go('/dashboard/');
  check('dashboard tanpa login dialihkan ke login', await until(`location.pathname.startsWith('/login')`));

  // ================= PENULIS =================
  check('penulis: login masuk ke dashboard', await login(writer.email, writer.password) && (await path_()).startsWith('/dashboard'));
  check('penulis: menu sesuai peran', await until(`document.body.dataset.role === 'penulis'`) && (await ev(`(() => { const vis = (h) => { const a = document.querySelector('.sidebar-nav a[href="' + h + '"]'); return !!a && !a.hidden; }; return vis('/dashboard/news') && vis('/dashboard/activity') && !vis('/dashboard/users') && !vis('/dashboard/categories') && !vis('/dashboard/videos') && !vis('/dashboard/settings'); })()`)) === true);
  await go('/dashboard/users/');
  check('penulis: halaman akun redaksi dialihkan', await until(`location.pathname === '/dashboard' || location.pathname === '/dashboard/'`));
  const writerTitle = `Tulisan Penulis Uji ${run}`;
  await go('/dashboard/news/create/');
  await until(`document.getElementById('category').options.length > 2`);
  check('penulis: isian nama penulis & unggulan disembunyikan', (await ev(`getComputedStyle(document.getElementById('author').closest('.sb-field')).display === 'none' && getComputedStyle(document.getElementById('is-featured').closest('.sb-section')).display === 'none'`)) === true);
  await ev(`(() => { const t = document.getElementById('post-title'); t.textContent = ${js(writerTitle)}; t.dispatchEvent(new Event('input')); document.querySelector('.block-para').innerHTML = 'Isi tulisan penulis uji.'; return true; })()`);
  await fill('#category', 'Pendidikan');
  await click('#publish-btn');
  check('penulis: terbitkan berita', await until(`location.pathname.startsWith('/dashboard/news') && !location.pathname.includes('create')`, 12000));
  const writerNews = await (await api(`/news/slug/${slug.replace(/^berita-uji-form/, 'tulisan-penulis-uji')}?track=0`)).json().catch(() => ({}));
  check('penulis: nama di berita = nama akun', writerNews.author === writer.name && writerNews.createdByName === writer.name, writerNews);
  await go('/dashboard/news/');
  check('penulis: daftar berita hanya tulisannya', await until(`document.querySelectorAll('.news-row').length === 1 && document.querySelector('.news-row .td-title').textContent === ${js(writerTitle)}`));
  await go(`/dashboard/news/edit?id=${created.ID}`);
  check('penulis: berita orang lain hanya baca', await until(`document.getElementById('save-indicator')?.textContent.includes('Hanya baca') || document.body.textContent.includes('Anda hanya dapat mengubah tulisan Anda sendiri')`));
  await go(`/dashboard/news/edit?id=${writerNews.ID}`);
  check('penulis: riwayat perubahan tampil di halaman edit', await until(`document.getElementById('history-list').textContent.includes(${js(writer.name)}) && document.getElementById('history-who').textContent.includes('Dibuat oleh akun')`));
  check('logout penulis', await logout());

  // ================= PENGGUNA =================
  const userEmail = `pembaca-${run}@contoh.id`;
  await go('/register');
  check('daftar: tautan Kebijakan Privasi menuju halamannya', (await ev(`[...document.querySelectorAll('a')].some((a) => a.textContent.trim() === 'Kebijakan Privasi' && a.getAttribute('href') === '/halaman/kebijakan-privasi')`)) === true);
  {
    const pv = await pageHas('/halaman/kebijakan-privasi', 'Data yang tersimpan di perangkat Anda');
    check('halaman Kebijakan Privasi tampil', pv.status === 200 && pv.has, pv);
    check('footer: tautan Kebijakan Privasi', (await pageHas('/', 'href="/halaman/kebijakan-privasi"')).has);
  }
  await fill('#name', 'Pembaca Uji');
  await fill('#email', userEmail);
  await fill('#password', 'rahasia-awal-1');
  await fill('#confirm-password', 'rahasia-awal-1');
  await ev(`document.getElementById('terms').checked = true`);
  await submit('#register-form');
  check('daftar akun lewat form', await until(`location.pathname.startsWith('/user')`, 12000));
  check('profil pengguna termuat', await until(`document.getElementById('p-name')?.textContent === 'Pembaca Uji'`));

  await go(`/berita/${slug}`);
  check('komentar: form muncul setelah login', await until(`getComputedStyle(document.getElementById('main-comment-form')).display !== 'none'`));
  await fill('#comment-content', 'Artikel yang sangat bermanfaat, terima kasih.');
  await submit('#comment-form');
  check('komentar: terkirim dan tampil', await until(`document.getElementById('comments-list').textContent.includes('sangat bermanfaat')`));
  await until(`!!document.querySelector('.btn-like')`);
  await click('.btn-like');
  check('komentar: suka', await until(`document.querySelector('.btn-like').textContent.trim() === '1'`, 6000) || (await api(`/comments/news/${created.ID}`).then((r) => r.json())).some((c) => c.like_count === 1));
  check('simpan berita: tombol muncul', await until(`!document.getElementById('bookmark-btn').hidden`));
  await click('#bookmark-btn');
  check('simpan berita', await until(`document.getElementById('bm-text').textContent === 'Tersimpan'`));
  // --- daftar event berbayar dengan bukti transfer
  await go(`/event/webinar-uji-${run}`);
  check('event: form pendaftaran terisi dari akun', await until(`document.getElementById('reg-email')?.value === ${js(userEmail)}`));
  await fill('#reg-phone', '081234567890');
  await upload('#reg-proof');
  check('event: unggah bukti transfer', await until(`document.getElementById('proof-url').value.includes('/uploads/')`));
  check('event: rekening tujuan tampil', (await ev(`document.body.textContent.includes(${js(`77${run}`)})`)) === true);
  await submit('#reg-form');
  check('event: pendaftaran terkirim', await until(`getComputedStyle(document.getElementById('success-modal')).display !== 'none' && /^TIC-/.test(document.getElementById('modal-ticket-code').textContent)`));
  await go('/user/tickets/');
  check('Tiket Saya: menunggu verifikasi', await until(`document.getElementById('tickets-list').textContent.includes(${js(`Webinar Uji ${run}`)}) && !!document.querySelector('.ticket-card .badge-waiting')`));
  // --- rekomendasi: "Pilihan untuk Anda" muncul setelah pembaca punya riwayat baca
  await go('/');
  check('beranda: Pilihan untuk Anda tersembunyi sebelum ada minat', (await ev(`document.getElementById('for-you').hidden`)) === true || (await ev(`document.querySelectorAll('#for-you-grid .for-you-card').length >= 3`)) === true);
  // pencarian diurutkan menurut relevansi (BM25): "mahasiswa unsoed" → berita kampus Unsoed
  const unsoedIds = ((await (await api('/news?q=mahasiswa%20unsoed&limit=3&lite=1')).json()) || []).map((a) => a.ID);
  for (const id of unsoedIds.slice(0, 3)) {
    await go(`/berita/${(await (await api(`/news/${id}`)).json()).slug}`);
    await until(`document.readyState === 'complete'`);
    await sleep(800); // riwayat baca dicatat setelah halaman dibuka
  }
  await go('/');
  check('beranda: Pilihan untuk Anda tampil (≥3 berita)', await until(`!document.getElementById('for-you').hidden && document.querySelectorAll('#for-you-grid .for-you-card').length >= 3`, 12000));
  check('beranda: Pilihan untuk Anda tidak berisi berita yang sudah dibaca', (await ev(`[...document.querySelectorAll('#for-you-grid .for-you-card')].every((a) => !${js(unsoedIds)}.some((id) => a.href.endsWith('/' + id)))`)) === true);
  check('berita: Berita Terkait dari rekomendasi (nyambung)', await (async () => {
    await go(`/berita/${(await (await api(`/news/${unsoedIds[0]}`)).json()).slug}`);
    return (await ev(`[...document.querySelectorAll('.related-card .related-title')].filter((e) => /unsoed|alumni|universitas|kampus|mahasiswa/i.test(e.textContent)).length >= 2`)) === true;
  })());
  await go('/user/bookmarks/');
  check('halaman Berita Disimpan memuat berita', await until(`document.getElementById('bookmark-list').textContent.includes(${js(run)})`));
  await click('#bookmark-list .icon-btn');
  check('Berita Disimpan: hapus satu berita', await until(`document.querySelectorAll('#bookmark-list .empty').length === 1`));
  await go('/user/history/');
  check('Riwayat Baca memuat berita', await until(`document.getElementById('history-list').textContent.includes(${js(run)})`));
  const histRows = await ev(`document.querySelectorAll('#history-list .row').length`);
  await click('#history-list .icon-btn');
  check('Riwayat Baca: hapus satu berita', await until(`document.querySelectorAll('#history-list .row').length === ${histRows - 1}`), histRows);
  await go('/user/inbox/');
  check('Kotak Masuk memuat pesan selamat datang', await until(`document.getElementById('notif-list').textContent.includes('Selamat datang')`));
  await until(`getComputedStyle(document.getElementById('mark-all-read')).display !== 'none'`, 3000);
  await click('#mark-all-read');
  check('tandai semua dibaca', await until(`document.querySelectorAll('.notif-card.unread').length === 0`));

  await go('/user/edit/');
  await until(`document.getElementById('name').value === 'Pembaca Uji'`);
  await upload('#avatar-input');
  check('profil: unggah foto', await until(`document.getElementById('avatar-url').value.includes('/uploads/')`));
  await fill('#name', 'Pembaca Diubah');
  await fill('#bio', 'Suka membaca berita pendidikan.');
  await submit('#edit-profile-form');
  check('profil: simpan', await until(`location.pathname.startsWith('/user') && document.getElementById('p-name')?.textContent === 'Pembaca Diubah'`, 12000));
  check('profil: bio & foto tampil', await until(`document.getElementById('p-bio').textContent.includes('Suka membaca') && document.getElementById('p-avatar').naturalWidth > 0`));

  await go('/user/edit/');
  await until(`!document.getElementById('remove-photo').hidden`);
  await fill('#name', ' ');
  await submit('#edit-profile-form');
  check('profil: nama kosong ditolak', await until(`document.getElementById('name-hint').textContent.includes('wajib')`));
  await fill('#name', 'Pembaca Diubah');
  await click('#remove-photo');
  await submit('#edit-profile-form');
  check('profil: hapus foto', await until(`location.pathname.replace(/\\/$/, '') === '/user' && document.getElementById('notify').textContent.includes('tersimpan') && document.getElementById('p-avatar').hidden`, 12000));
  check('profil: terakhir dibaca tampil', await until(`document.querySelectorAll('#recent .row-title').length > 0`));
  // --- sakelar newsletter: daftar → menunggu konfirmasi
  await until(`!document.getElementById('news-switch').disabled`);
  await click('#news-switch');
  check('profil: sakelar newsletter mendaftar', await until(`!document.getElementById('news-switch').disabled && /konfirmasi|setiap pagi/.test(document.getElementById('news-note').textContent) && document.getElementById('notify').textContent !== ''`));
  // --- HP kecil: semua halaman akun muat di layar dan tab bawah tampil
  await send('Emulation.setDeviceMetricsOverride', { width: 320, height: 640, deviceScaleFactor: 1, mobile: true });
  for (const p of ['', '/edit', '/password', '/history', '/bookmarks', '/inbox', '/tickets']) {
    await go(`/user${p}`);
    await until(`!document.querySelector('main .sk')`);
    const wide = await ev(`(() => { const w = document.documentElement.clientWidth; const inChips = (e) => e.closest('.chips');
      return [...document.querySelectorAll('body *')].filter((e) => !inChips(e) && e.getBoundingClientRect().width > 1 && e.getBoundingClientRect().right > w + 1).map((e) => e.tagName + '.' + e.className).slice(0, 4)
        .concat(document.documentElement.scrollWidth > w ? ['bergeser ke samping'] : []); })()`);
    check(`HP 320px: /user${p} muat di layar`, Array.isArray(wide) && wide.length === 0, wide);
  }
  check('HP: kolom isian ≥16px (tidak membesar sendiri di iPhone) & tombol ≥40px', (await (async () => {
    await go('/user/password');
    return ev(`[...document.querySelectorAll('main input.input')].every((e) => parseFloat(getComputedStyle(e).fontSize) >= 16) && [...document.querySelectorAll('main button, nav a')].filter((e) => e.offsetParent).every((e) => e.getBoundingClientRect().height >= 40)`);
  })()) === true);
  await send('Emulation.setDeviceMetricsOverride', { width: 1300, height: 950, deviceScaleFactor: 1, mobile: false });

  await go('/user/password/');
  await fill('#old-password', 'rahasia-awal-1');
  await fill('#new-password', 'rahasia-baru-2');
  await fill('#confirm-password', 'beda');
  await submit('#password-form');
  check('ganti password: ulangan beda ditolak (pesan di kolomnya)', await until(`document.getElementById('confirm-password-hint').textContent.includes('tidak sama') && document.activeElement.id === 'confirm-password'`));
  await click('[data-show="new-password"]');
  check('ganti password: tombol mata menampilkan password', (await ev(`document.getElementById('new-password').type === 'text' && document.querySelector('[data-show="new-password"]').getAttribute('aria-label').startsWith('Sembunyikan')`)) === true);
  check('ganti password: satu ikon mata yang tampak', (await ev(`[...document.querySelectorAll('[data-show]')].every((b) => [...b.querySelectorAll('svg')].filter((i) => i.getBoundingClientRect().width > 0).length === 1)`)) === true);
  await fill('#new-password', 'abc');
  check('ganti password: terlalu pendek dijelaskan', await until(`document.getElementById('new-password-hint').textContent.includes('Kurang 3')`));
  await fill('#new-password', 'rahasia-baru-2');
  check('ganti password: kekuatan password tampil', Number(await ev(`document.getElementById('meter').dataset.level`)) >= 3);
  await fill('#old-password', 'salah-total');
  await fill('#confirm-password', 'rahasia-baru-2');
  await submit('#password-form');
  check('ganti password: password lama salah ditolak', await until(`document.getElementById('old-password-hint').textContent.includes('salah')`));
  await fill('#old-password', 'rahasia-awal-1');
  await submit('#password-form');
  check('ganti password: berhasil', await until(`document.getElementById('notify').textContent.includes('berhasil') && document.getElementById('new-password').value === ''`));
  await go(`/berita/${slug}`);
  await until(`!document.getElementById('account').hidden`);
  check('header pembaca: tanpa Dashboard redaksi', (await ev(`document.getElementById('accountDashboard').hidden`)) === true);
  await click('#accountBtn');
  await click('#accountLogout');
  check('logout lewat menu avatar (tetap di berita)', await until(`document.readyState === 'complete' && !document.getElementById('authBtn').hidden && document.getElementById('account').hidden && location.pathname.startsWith('/berita/')`) && (await (async () => { await go('/user'); return until(`location.pathname === '/login'`); })()));
  check('login dengan password baru', await login(userEmail, 'rahasia-baru-2') && (await path_()).startsWith('/user'));
  await logout();

  // ================= ADMIN: bersih-bersih =================
  await login(ADMIN.email, ADMIN.password);
  // --- kontributor menulis (lewat API), admin menyetujui lewat panel di halaman edit
  const konEmail = `kontributor-${run}@contoh.id`;
  check('akun kontributor dibuat', (await ev(`fetch('/api/admin/users', { method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: 'Kontributor Uji ${run}', email: ${js(konEmail)}, password: 'rahasia-kontributor', role: 'kontributor' }) }).then((r) => r.status)`)) === 201);
  const konLogin = await (await api('/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email: konEmail, password: 'rahasia-kontributor' }) })).json();
  const konNews = (await (await api('/news', { method: 'POST', headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${konLogin.token}` }, body: JSON.stringify({ title: `Tulisan Kontributor Uji ${run}`, content: '<p>Isi kontributor.</p>', category: 'Pendidikan', status: 'published' }) })).json()).data || {};
  check('kontributor: tulisan menunggu persetujuan', konNews.status === 'review', konNews);
  await go('/dashboard/');
  check('ringkasan: pemberitahuan menunggu persetujuan', await until(`!document.getElementById('review-alert').hidden && Number(document.getElementById('review-count').textContent) >= 1`));
  await go('/dashboard/news/?status=review');
  check('daftar berita: saring menunggu persetujuan', await until(`[...document.querySelectorAll('.news-row')].some((r) => r.textContent.includes(${js(`Tulisan Kontributor Uji ${run}`)}) && r.textContent.includes('Menunggu persetujuan'))`));
  await go(`/dashboard/news/edit?id=${konNews.ID}`);
  check('edit: panel persetujuan tampil', await until(`!document.getElementById('review-panel').hidden`));
  await click('#review-reject');
  check('edit: kembalikan tanpa catatan ditolak (modal)', await modalHas('Tuliskan catatan perbaikan'));
  await closeModal();
  await click('#review-approve');
  check('edit: setujui → terbit di situs', await until(`location.search.includes('status=review')`, 12000) && (await pageHas(`/berita/${konNews.slug}`, 'Isi kontributor.')).status === 200);
  check('hapus tulisan kontributor', (await ev(`fetch('/api/news/${konNews.ID}', { method: 'DELETE', credentials: 'include' }).then((r) => r.ok)`)) === true);

  await go('/dashboard/registrations/');
  const regRow = `[...document.querySelectorAll('#reg-rows tr')].find((r) => r.dataset.email === ${js(userEmail)})`;
  check('pendaftaran: tampil dengan bukti', await until(`!!${regRow} && !!${regRow}.querySelector('a[href*="/uploads/"]')`));
  await ev(`${regRow}.querySelector('.reg-verify').click()`);
  check('pendaftaran: verifikasi', await until(`${regRow}?.textContent.includes('Terverifikasi')`));
  check('peserta: tiket terverifikasi', (await ev(`fetch('/api/admin/registrations', { credentials: 'include' }).then((r) => r.json()).then((d) => d.data.some((x) => x.email === ${js(userEmail)} && x.status === 'verified'))`)) === true);
  await go('/dashboard/events/');
  await until(`!!${eventRow}`);
  await ev(`${eventRow}.querySelector('.ev-delete').click()`);
  check('event: hapus → hilang dari situs', await until(`!${eventRow}`) && (await pageHas(`/event/webinar-uji-${run}`, 'x')).status === 404);
  await ev(`[...document.querySelectorAll('#bank-rows tr')].find((r) => r.textContent.includes(${js(`77${run}`)})).querySelector('button').click()`);
  check('rekening: hapus', await until(`!document.getElementById('bank-rows').textContent.includes(${js(`77${run}`)})`));
  await go('/dashboard/pages/');
  await until(`[...document.querySelectorAll('#page-rows tr')].some((r) => r.dataset.title === ${js(`Tentang Kami ${run}`)})`);
  await ev(`[...document.querySelectorAll('#page-rows tr')].find((r) => r.dataset.title === ${js(`Tentang Kami ${run}`)}).querySelector('.pg-delete').click()`);
  check('halaman: hapus → 404', await until(`![...document.querySelectorAll('#page-rows tr')].some((r) => r.dataset.title === ${js(`Tentang Kami ${run}`)})`) && (await pageHas(`/halaman/tentang-kami-${run}`, 'x')).status === 404);

  await go('/dashboard/activity/');
  check('riwayat: aktivitas penulis tercatat', await until(`[...document.querySelectorAll('#activity-rows tr')].some((r) => r.textContent.includes(${js(writer.name)}) && r.textContent.includes('Membuat') && r.textContent.includes(${js(`Tulisan Penulis Uji ${run}`)}))`));
  check('hapus berita penulis', (await ev(`fetch('/api/news/' + ${js(String((await (await api(`/news?q=${encodeURIComponent(`Tulisan Penulis Uji ${run}`)}`)).json())[0]?.ID))}, { method: 'DELETE', credentials: 'include' }).then((r) => r.ok)`)) === true);
  await go('/dashboard/users/');
  await fill('#user-search', `penulis-${run}@contoh.id`);
  const writerRow2 = `[...document.querySelectorAll('#user-rows tr')].find((r) => r.dataset.email === ${js(`penulis-${run}@contoh.id`)})`;
  await until(`!!${writerRow2}`);
  await ev(`${writerRow2}.querySelector('.u-edit').click()`);
  await ev(`document.getElementById('u-suspended').checked = true`);
  await submit('#user-form');
  check('akun redaksi: nonaktifkan penulis', await until(`${writerRow2}?.textContent.includes('Nonaktif')`));
  check('akun nonaktif tidak bisa masuk', (await api('/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ email: `penulis-${run}@contoh.id`, password: 'rahasia-penulis-1' }) })).status === 403);
  await go('/dashboard/videos/');
  const videoRow2 = `[...document.querySelectorAll('#video-rows tr')].find((r) => r.dataset.title === ${js(`EnhaPodcast Uji ${run}`)})`;
  await until(`!!${videoRow2}`);
  await ev(`${videoRow2}.querySelector('.v-delete').click()`);
  check('video: hapus → hilang dari beranda', await until(`!${videoRow2}`) && await eventually('/', `EnhaPodcast Uji ${run}`, false));
  await fill('#video_section_title', '');
  await submit('#video-settings');

  // --- kontributor: dari HP, tamu mengisi satu formulir (akun + pendaftaran) → admin menyetujui → bisa menulis
  await logout();
  const calon = { name: `Calon Wartawan ${run}`, email: `calon-${run}@contoh.id`, campus: `Universitas Uji ${run}` };
  const K = (name) => `#apply [name="${name}"]`;
  const kErr = (text) => until(`!document.getElementById('form-error').hidden && document.getElementById('form-error').textContent.includes(${js(text)})`);
  const tooWide = `(() => { const w = document.documentElement.clientWidth; return [...document.querySelectorAll('main *, .ktr *')].filter((e) => e.getBoundingClientRect().width > 1 && e.getBoundingClientRect().right > w + 1).map((e) => e.tagName + '.' + e.className).slice(0, 4).concat(document.documentElement.scrollWidth > w ? ['bergeser ke samping'] : []); })()`;
  await send('Emulation.setDeviceMetricsOverride', { width: 320, height: 640, deviceScaleFactor: 1, mobile: true });
  await go('/kontributor');
  let wideK = await ev(tooWide);
  check('HP 320px: halaman kontributor muat di layar', Array.isArray(wideK) && wideK.length === 0, wideK);
  check('kontributor: huruf kolom ≥16px (iPhone tidak memperbesar halaman)', (await ev(`[...document.querySelectorAll('#apply input:not([type=radio]), #apply textarea')].every((e) => parseFloat(getComputedStyle(e).fontSize) >= 16 && e.offsetHeight >= 44)`)) === true);
  await submit('#apply');
  check('kontributor: peran wajib dipilih', await kErr('mendaftar sebagai'));
  await click(`${K('kind')}[value="mahasiswa"]`);
  await fill(K('campus'), calon.campus);
  await fill(K('phone'), '0281 641000');
  await submit('#apply');
  check('kontributor: nomor yang bukan WhatsApp ditolak', await kErr('WhatsApp'));
  await fill(K('phone'), '0812 3456 7890');
  await fill(K('name'), calon.name);
  await fill(K('email'), calon.email);
  await fill(K('password'), '123');
  await submit('#apply');
  check('kontributor: password pendek ditolak, akun belum dibuat', await kErr('minimal 6') && (await ev(`fetch('/api/auth/session').then((r) => r.json()).then((d) => d.loggedIn)`)) === false);
  await go('/');
  await go('/kontributor');
  check('kontributor: isian tidak hilang, password tidak disimpan', (await ev(`(() => { const f = document.getElementById('apply').elements; return [f.kind.value, f.campus.value, f.phone.value, f.email.value, f.password.value].join('|'); })()`)) === `mahasiswa|${calon.campus}|0812 3456 7890|${calon.email}|`);
  await fill(K('password'), 'rahasia-calon-1');
  await submit('#apply');
  check('kontributor: terkirim, statusnya tampil', await until(`document.getElementById('apply')?.hidden && document.getElementById('status-tag').textContent === 'Menunggu persetujuan' && document.getElementById('status-text').textContent.includes('+6281234567890')`, 15000));
  wideK = await ev(tooWide);
  check('HP 320px: status pendaftaran muat di layar', Array.isArray(wideK) && wideK.length === 0, wideK);

  await ev(`fetch('/api/auth/logout', { method: 'POST', credentials: 'include' }).then((r) => r.ok)`);
  await login(ADMIN.email, ADMIN.password);
  await go('/dashboard');
  check('dashboard: pendaftar kontributor diberitahukan', await until(`!document.getElementById('applicant-alert').hidden && Number(document.getElementById('applicant-count').textContent) >= 1`));
  await go('/dashboard/contributors');
  const calonRow = `[...document.querySelectorAll('#list .item')].find((r) => r.dataset.email === ${js(calon.email)})`;
  check('dashboard kontributor: pendaftar tampil dengan tombol WhatsApp', await until(`(${calonRow}?.querySelector('.wa')?.href || '').startsWith('https://wa.me/6281234567890?text=')`));
  wideK = await ev(tooWide);
  check('HP 320px: dashboard kontributor muat di layar', Array.isArray(wideK) && wideK.length === 0, wideK);
  await ev(`${calonRow}.querySelector('.reject').click()`);
  await submit('#reject-form');
  check('dashboard kontributor: menolak wajib beralasan', await modalHas('alasan'));
  await closeModal();
  await click('#reject-cancel');
  await ev(`${calonRow}.querySelector('.approve').click()`);
  await ev(`document.querySelector('.cm-ok')?.click()`);
  check('dashboard kontributor: disetujui, hilang dari antrean', await until(`!${calonRow}`));
  await click('.tab[data-status="disetujui"]');
  check('dashboard kontributor: pindah ke Disetujui sebagai Kontributor', await until(`(${calonRow}?.textContent || '').includes('Peran sekarang: Kontributor')`));
  await fill('#contest', `Sayembara uji ${run}`);
  await submit('#contest-form');
  check('sayembara: pengumuman tampil di halaman kontributor', await until(`document.getElementById('contest-ok').textContent === 'Tersimpan'`) && await eventually('/kontributor', `Sayembara uji ${run}`));
  await fill('#contest', '');
  await submit('#contest-form');
  await until(`document.getElementById('contest-ok').textContent === 'Tersimpan'`);
  await send('Emulation.clearDeviceMetricsOverride');
  await logout();
  await login(calon.email, 'rahasia-calon-1');
  check('kontributor: setelah disetujui masuk ke dashboard', await until(`location.pathname.startsWith('/dashboard')`));
  await go('/kontributor');
  check('kontributor: halaman berganti menjadi tombol Tulis berita', await until(`document.getElementById('status-act').textContent.includes('Tulis berita') && document.getElementById('apply').hidden`));
  await ev(`fetch('/api/auth/logout', { method: 'POST', credentials: 'include' }).then((r) => r.ok)`);
  await login(ADMIN.email, ADMIN.password);
  check('kontributor: hapus akun uji', (await ev(`fetch('/api/admin/users?q=${encodeURIComponent(calon.email)}', { credentials: 'include' }).then((r) => r.json()).then((l) => fetch('/api/admin/users/' + l[0].id, { method: 'DELETE', credentials: 'include' })).then((r) => r.ok)`)) === true);

  await go('/dashboard/comments/');
  check('analisis komentar memuat komentar', await until(`document.getElementById('comments-list').textContent.includes('sangat bermanfaat')`));
  await ev(`[...document.querySelectorAll('.comment-item')].find((c) => c.textContent.includes('sangat bermanfaat')).querySelector('.btn-danger').click()`);
  check('hapus komentar', await until(`!document.getElementById('comments-list').textContent.includes('sangat bermanfaat')`));

  await go('/dashboard/news/');
  await fill('#search-input', `Uji Form ${run}`);
  check('daftar berita: cari', await until(`document.querySelectorAll('.news-row').length === 1`));
  await click('.action-delete');
  await click('#confirm-delete-btn');
  check('hapus berita', await until(`document.querySelectorAll('.news-row').length === 0`));
  p = await pageHas(`/berita/${slug}`, title);
  check('situs: berita terhapus langsung hilang (404)', p.status === 404, p.status);
  check('situs: hilang dari beranda', !(await pageHas('/', title)).has);
  check('situs: hilang dari kategori', !(await pageHas('/kategori/pendidikan', title)).has);
  check('situs: hilang dari pencarian', (await (await api(`/news?q=${encodeURIComponent('Uji Form ' + run)}`)).json()).length === 0);
  await logout();
} catch (e) {
  failures.push(`berhenti: ${e.stack || e}`);
}

check('tanpa error JavaScript di halaman', jsErrors.length === 0, jsErrors.slice(0, 5));
check('tanpa dialog bawaan browser (konfirmasi & pesan memakai modal situs)', nativeDialogs.length === 0, nativeDialogs.slice(0, 5));
ws.close();
chrome.kill();
console.log(`\nFORM LULUS ${pass}, GAGAL ${failures.length}`);
failures.forEach((f) => console.log('  ✗ ' + f));
if (process.env.GITHUB_ACTIONS) console.log(`::${failures.length ? 'error' : 'notice'}::Form lulus ${pass}, gagal ${failures.length}%0A${failures.join('%0A')}`);
process.exit(failures.length ? 1 : 0);
