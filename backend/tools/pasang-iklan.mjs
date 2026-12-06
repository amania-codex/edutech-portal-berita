// Pasang satu paket iklan (foto + posisi) ke situs lewat API, tanpa klik di dashboard.
//
//   node backend/tools/pasang-iklan.mjs deploy/iklan/danapathi
//   node backend/tools/pasang-iklan.mjs deploy/iklan/danapathi --ganti   (pasang ulang: yang lama dihapus dulu)
//
// Isi folder: foto-foto + iklan.json (judul, posisi, gambar, gambarHP, tautan).
// Alamat & akun admin dibaca dari backend/.env (PORT, ADMIN_EMAIL, ADMIN_PASSWORD) atau variabel
// lingkungan BASE_URL / ADMIN_EMAIL / ADMIN_PASSWORD. Bila password di .env sudah tidak berlaku,
// skrip menanyakannya. Aman dijalankan berulang: iklan yang sudah terpasang dilewati.
import fs from 'node:fs';
import path from 'node:path';
import readline from 'node:readline/promises';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const args = process.argv.slice(2);
const replace = args.includes('--ganti');
const folder = path.resolve(args.find((a) => !a.startsWith('--')) || path.join(root, 'deploy/iklan/danapathi'));
const POSISI = ['header', 'konten', 'carousel', 'kanan', 'kiri', 'tengah'];

function readEnv(file) {
  const out = {};
  if (!fs.existsSync(file)) return out;
  for (const line of fs.readFileSync(file, 'utf8').replace(/^﻿/, '').split(/\r?\n/)) {
    const m = line.match(/^\s*([A-Z_]+)\s*=\s*(.*?)\s*$/);
    if (m) out[m[1]] = m[2].replace(/^(['"])(.*)\1$/, '$2');
  }
  return out;
}
const fail = (msg) => {
  console.error(`\n✗ ${msg}`);
  process.exit(1);
};

const env = { ...readEnv(path.join(root, 'backend/.env')), ...process.env };
const BASE = (env.BASE_URL || `http://127.0.0.1:${env.PORT || 3000}`).replace(/\/$/, '');
const manifestFile = path.join(folder, 'iklan.json');
if (!fs.existsSync(manifestFile)) fail(`Tidak ada ${manifestFile}`);
const manifest = JSON.parse(fs.readFileSync(manifestFile, 'utf8'));
const items = manifest.iklan || [];
for (const it of items) {
  if (!it.judul || !POSISI.includes(it.posisi)) fail(`Isian tidak lengkap/posisi tidak dikenal: ${JSON.stringify(it)}`);
  for (const f of [it.gambar, it.gambarHP].filter(Boolean)) if (!fs.existsSync(path.join(folder, f))) fail(`Foto tidak ditemukan: ${path.join(folder, f)}`);
}

async function api(method, p, { token, body, form } = {}) {
  let res;
  try {
    res = await fetch(BASE + p, {
      method,
      headers: { ...(token ? { Authorization: `Bearer ${token}` } : {}), ...(body ? { 'Content-Type': 'application/json' } : {}) },
      body: form || (body ? JSON.stringify(body) : undefined),
    });
  } catch {
    fail(`Backend tidak bisa dihubungi di ${BASE}. Pastikan backend menyala (pm2 status edutech-backend).`);
  }
  const text = await res.text();
  let data;
  try { data = JSON.parse(text); } catch { data = text; }
  return { status: res.status, data };
}
const errorOf = (r) => r.data?.error || r.data?.message || JSON.stringify(r.data).slice(0, 200);

async function login() {
  let email = env.ADMIN_EMAIL || 'admin@edutech.id';
  let password = env.ADMIN_PASSWORD || '';
  for (let attempt = 0; attempt < 3; attempt++) {
    if (password) {
      const r = await api('POST', '/api/auth/login', { body: { email, password } });
      if (r.status === 200 && r.data.token) {
        if (r.data.user?.role !== 'admin') fail('Akun ini bukan admin. Poster hanya bisa dipasang oleh admin.');
        return r.data.token;
      }
      if (r.status === 429) fail('Terlalu banyak percobaan masuk. Tunggu 1 menit lalu jalankan lagi.');
      console.log(`  Masuk sebagai ${email} gagal: ${errorOf(r)}`);
    }
    if (!process.stdin.isTTY) fail('Password admin salah/kosong. Jalankan dengan ADMIN_EMAIL=... ADMIN_PASSWORD=... di depan perintah.');
    const rl = readline.createInterface({ input: process.stdin, output: process.stdout });
    email = (await rl.question(`  Email admin [${email}]: `)).trim() || email;
    password = await rl.question('  Password admin: ');
    rl.close();
  }
  fail('Gagal masuk sebagai admin.');
}

console.log(`Pasang iklan dari ${path.relative(root, folder) || folder} ke ${BASE}`);
const token = await login();
console.log('  ✓ masuk sebagai admin');

const existing = await api('GET', '/api/admin/banners', { token });
if (existing.status !== 200) fail(`Tidak bisa membaca daftar poster: ${errorOf(existing)}`);
const same = (b, it) => b.title === it.judul && b.placement === it.posisi;

if (replace) {
  for (const b of existing.data.filter((b) => items.some((it) => same(b, it)))) {
    const r = await api('DELETE', `/api/admin/banners/${b.id}`, { token });
    console.log(`  ${r.status === 200 ? '−' : '✗'} hapus poster lama: ${b.title} (${b.placement})`);
  }
}

const uploaded = new Map();
async function upload(file) {
  if (uploaded.has(file)) return uploaded.get(file);
  const form = new FormData();
  form.append('image', new Blob([fs.readFileSync(path.join(folder, file))]), file);
  const r = await api('POST', '/api/upload', { token, form });
  if (r.status !== 200 || !r.data.url) fail(`Gagal mengunggah ${file}: ${errorOf(r)}`);
  uploaded.set(file, r.data.url);
  return r.data.url;
}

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
