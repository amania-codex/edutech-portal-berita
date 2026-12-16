// Terbitkan satu paket berita (teks + foto) ke situs lewat API, tanpa klik di dashboard.
//
//   node backend/tools/pasang-berita.mjs deploy/berita/<folder>
//   node backend/tools/pasang-berita.mjs deploy/berita/<folder> --ganti   (perbarui berita yang sudah terbit)
//
// Isi folder: berita.json (judul, slug, ringkasan, kategori, penulis, tag, gambar), isi.html, dan foto.
// Foto di dalam isi ditulis src="foto:nama-berkas.jpg". Aman dijalankan berulang: berita yang sudah
// terbit dilewati. Akun admin: lihat api-admin.mjs.
import fs from 'node:fs';
import path from 'node:path';
import { BASE, api, errorOf, fail, login, root, uploader } from './api-admin.mjs';

const args = process.argv.slice(2);
const replace = args.includes('--ganti');
const target = args.find((a) => !a.startsWith('--'));
if (!target) fail('Sebutkan foldernya, mis. node backend/tools/pasang-berita.mjs deploy/berita/nama-folder');
const folder = path.resolve(target);
for (const f of ['berita.json', 'isi.html']) if (!fs.existsSync(path.join(folder, f))) fail(`Tidak ada ${path.join(folder, f)}`);

const item = JSON.parse(fs.readFileSync(path.join(folder, 'berita.json'), 'utf8'));
let content = fs.readFileSync(path.join(folder, 'isi.html'), 'utf8').trim();
for (const key of ['judul', 'slug', 'kategori', 'gambar']) if (!item[key]) fail(`berita.json: "${key}" belum diisi`);
const photos = [...new Set([...content.matchAll(/src="foto:([^"]+)"/g)].map((m) => m[1]))];
for (const f of [item.gambar, ...photos]) if (!fs.existsSync(path.join(folder, f))) fail(`Foto tidak ditemukan: ${path.join(folder, f)}`);

console.log(`Pasang berita "${item.judul}" ke ${BASE}`);
const token = await login();

const page = `/api/news/slug/${item.slug}?track=0`;
const old = await api('GET', page);
if (old.status === 200 && !replace) {
  console.log(`\n✓ Sudah terbit, dilewati: /berita/${item.slug}\n  Untuk memperbaruinya, tambahkan --ganti.`);
} else {
  await publish();
}

async function publish() {
  const categories = await api('GET', '/api/categories');
  if (!(categories.data || []).some((c) => c.name === item.kategori)) fail(`Kategori "${item.kategori}" tidak ada di situs.`);

  const upload = uploader(folder, token);
  const imageUrl = await upload(item.gambar);
  for (const f of photos) content = content.replaceAll(`src="foto:${f}"`, `src="${await upload(f)}"`);
  console.log(`  ✓ ${new Set([item.gambar, ...photos]).size} foto diunggah`);

  const body = {
    title: item.judul, slug: item.slug, excerpt: item.ringkasan || '', content, imageUrl,
    category: item.kategori, author: item.penulis || '', tags: item.tag || '', status: 'published',
  };
  const saved = old.status === 200
    ? await api('PUT', `/api/news/${old.data.ID}`, { token, body })
    : await api('POST', '/api/news', { token, body });
  if (saved.status >= 300) fail(`Gagal menyimpan berita: ${errorOf(saved)}`);

  // Periksa dari sisi pembaca
  const live = await api('GET', page);
  if (live.status !== 200 || live.data.title !== item.judul) fail('Berita tersimpan tetapi belum tampil. Cek Dashboard → Berita (mungkin slug-nya sudah dipakai berita di tempat sampah).');
  console.log(`\n✓ Berita ${old.status === 200 ? 'diperbarui' : 'terbit'}: /berita/${item.slug}\n  Muncul di beranda paling lama ±5 detik lagi.`);
}
