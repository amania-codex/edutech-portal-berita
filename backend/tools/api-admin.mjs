// Bagian bersama pasang-iklan.mjs dan pasang-berita.mjs: panggilan API, masuk sebagai admin, unggah foto.
// Alamat & akun admin dibaca dari backend/.env (PORT, ADMIN_EMAIL, ADMIN_PASSWORD) atau variabel
// lingkungan BASE_URL / ADMIN_EMAIL / ADMIN_PASSWORD. Bila password di .env sudah tidak berlaku,
// skrip menanyakannya.
import fs from 'node:fs';
import path from 'node:path';
import readline from 'node:readline/promises';
import { fileURLToPath } from 'node:url';

export const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');

function readEnv(file) {
  const out = {};
  if (!fs.existsSync(file)) return out;
  for (const line of fs.readFileSync(file, 'utf8').replace(/^﻿/, '').split(/\r?\n/)) {
    const m = line.match(/^\s*([A-Z_]+)\s*=\s*(.*?)\s*$/);
    if (m) out[m[1]] = m[2].replace(/^(['"])(.*)\1$/, '$2');
  }
  return out;
}
export const fail = (msg) => {
  console.error(`\n✗ ${msg}`);
  process.exit(1);
};

const env = { ...readEnv(path.join(root, 'backend/.env')), ...process.env };
export const BASE = (env.BASE_URL || `http://127.0.0.1:${env.PORT || 3000}`).replace(/\/$/, '');

export async function api(method, p, { token, body, form } = {}) {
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
export const errorOf = (r) => r.data?.error || r.data?.message || JSON.stringify(r.data).slice(0, 200);

export async function login() {
  let email = env.ADMIN_EMAIL || 'admin@edutech.id';
  let password = env.ADMIN_PASSWORD || '';
  for (let attempt = 0; attempt < 3; attempt++) {
    if (password) {
      const r = await api('POST', '/api/auth/login', { body: { email, password } });
      if (r.status === 200 && r.data.token) {
        if (r.data.user?.role !== 'admin') fail('Akun ini bukan admin.');
        console.log('  ✓ masuk sebagai admin');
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

/** Pengunggah foto dari satu folder; foto yang sama hanya diunggah sekali. */
export function uploader(folder, token) {
  const done = new Map();
  return async (file) => {
    if (done.has(file)) return done.get(file);
    const form = new FormData();
    form.append('image', new Blob([fs.readFileSync(path.join(folder, file))]), file);
    const r = await api('POST', '/api/upload', { token, form });
    if (r.status !== 200 || !r.data.url) fail(`Gagal mengunggah ${file}: ${errorOf(r)}`);
    done.set(file, r.data.url);
    return r.data.url;
  };
}
