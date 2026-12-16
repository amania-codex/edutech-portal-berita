// Pasang satu paket iklan (foto + posisi) ke situs lewat API, tanpa klik di dashboard.
//
//   node backend/tools/pasang-iklan.mjs deploy/iklan/danapathi
//   node backend/tools/pasang-iklan.mjs deploy/iklan/danapathi --ganti   (pasang ulang: yang lama dihapus dulu)
//
// Isi folder: foto-foto + iklan.json (judul, posisi, gambar, gambarHP, tautan).
// Aman dijalankan berulang: iklan yang sudah terpasang dilewati. Akun admin: lihat api-admin.mjs.
import fs from 'node:fs';
import path from 'node:path';
import { BASE, api, errorOf, fail, login, root, uploader } from './api-admin.mjs';

const args = process.argv.slice(2);
const replace = args.includes('--ganti');
const folder = path.resolve(args.find((a) => !a.startsWith('--')) || path.join(root, 'deploy/iklan/danapathi'));
const POSISI = ['header', 'konten', 'carousel', 'kanan', 'kiri', 'tengah'];

const manifestFile = path.join(folder, 'iklan.json');
if (!fs.existsSync(manifestFile)) fail(`Tidak ada ${manifestFile}`);
const manifest = JSON.parse(fs.readFileSync(manifestFile, 'utf8'));
const items = manifest.iklan || [];
for (const it of items) {
  if (!it.judul || !POSISI.includes(it.posisi)) fail(`Isian tidak lengkap/posisi tidak dikenal: ${JSON.stringify(it)}`);
  for (const f of [it.gambar, it.gambarHP].filter(Boolean)) if (!fs.existsSync(path.join(folder, f))) fail(`Foto tidak ditemukan: ${path.join(folder, f)}`);
}

console.log(`Pasang iklan dari ${path.relative(root, folder) || folder} ke ${BASE}`);
const token = await login();

const existing = await api('GET', '/api/admin/banners', { token });
if (existing.status !== 200) fail(`Tidak bisa membaca daftar poster: ${errorOf(existing)}`);
const same = (b, it) => b.title === it.judul && b.placement === it.posisi;

if (replace) {
  for (const b of existing.data.filter((b) => items.some((it) => same(b, it)))) {
    const r = await api('DELETE', `/api/admin/banners/${b.id}`, { token });
    console.log(`  ${r.status === 200 ? '−' : '✗'} hapus poster lama: ${b.title} (${b.placement})`);
  }
}

const upload = uploader(folder, token);
let added = 0;
let skipped = 0;
for (const it of items) {
  if (!replace && existing.data.some((b) => same(b, it))) {
    console.log(`  = sudah ada, dilewati: ${it.judul} (${it.posisi})`);
    skipped++;
    continue;
  }
  const image = await upload(it.gambar);
  const mobile = it.gambarHP ? await upload(it.gambarHP) : '';
  const r = await api('POST', '/api/admin/banners', {
    token,
    body: { title: it.judul, image_url: image, image_mobile_url: mobile, target_url: it.tautan ?? manifest.tautan ?? '', placement: it.posisi, is_active: true },
  });
  if (r.status !== 201) fail(`Gagal menyimpan ${it.judul} (${it.posisi}): ${errorOf(r)}`);
  console.log(`  + ${it.judul} → ${it.posisi}${mobile ? ' (dengan gambar versi HP)' : ''}`);
  added++;
}

// Periksa dari sisi publik: semua iklan paket ini tampil
const pub = await api('GET', '/api/banners');
const shown = items.filter((it) => (pub.data || []).some((b) => same(b, it) && b.is_active));
console.log(`\n✓ Selesai: ${added} dipasang, ${skipped} sudah ada. Tampil di situs: ${shown.length}/${items.length}.`);
if (shown.length !== items.length) fail('Ada iklan yang belum tampil. Cek Dashboard → Kelola Poster (mungkin nonaktif).');
console.log('  Iklan muncul di situs paling lama ±5 detik lagi.');
