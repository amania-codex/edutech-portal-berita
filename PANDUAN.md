# Panduan menjalankan portal berita

Arsip berita lama (edukator.id) sudah ikut di repo ini:

- teks berita: `backend/database/seed/berita.json.gz`, **dimuat otomatis** saat backend pertama kali dinyalakan pada database yang belum berisi arsip;
- gambar: `backend/public/uploads/wp/`, disajikan backend lewat `/uploads/wp/...`.

## Situs dinamis

Halaman dibuat saat dibuka. Menambah, mengubah, atau menghapus berita dari dashboard **langsung tampil**, tanpa build ulang. Build hanya perlu setelah **kode** berubah (`git pull`).

## Menjalankan di komputer sendiri

Butuh Go (versi di `backend/go.mod`), Node 22.12+, dan MySQL 8.

```bash
# 1. Backend (port 3000). Tabel dibuat dan berita dimuat otomatis.
cd backend
go run .
# tunggu: "SeedNews: 2817 berita arsip dimuat"

# 2. Tampilan, di terminal lain
cd frontend
npm ci
npx astro dev          # http://localhost:4321
```

Memastikan semua berita dan gambar tampil:

```bash
cd backend && MIN_NEWS=2817 node tools/check-images.mjs
```

Windows dengan Smart App Control aktif memblokir program Go buatan sendiri. Jalankan backend di server Linux (atau WSL).

## Produksi

1. Salin `backend/.env.example` menjadi `backend/.env` lalu isi. `PORT` (backend) dan `FRONTEND_PORT` (tampilan) harus port yang belum dipakai aplikasi lain.
2. Pasang semuanya:

   ```bash
   bash deploy/deploy.sh cek      # hanya memeriksa, tidak mengubah apa pun
   bash deploy/deploy.sh          # backup database (ditanya dulu), backend dan tampilan (pm2), periksa berita
   ```

   Skrip bertanya dulu apakah database perlu dicadangkan ke `~/backup-edutech/` (jawab `y` atau `t`). Agar tidak ditanya, tambahkan `--backup` atau `--tanpa-backup`. Bila versi baru gagal menyala, versi sebelumnya dinyalakan lagi.
3. nginx: arahkan root situs ke `frontend/dist/client`, lalu tempel isi `deploy/nginx-lokasi.conf` (sesuaikan port).
4. Agar backend dan tampilan hidup lagi setelah server restart, tambahkan ke `crontab -e`:
   `@reboot PATH=<isi dari: echo $PATH> pm2 resurrect`
5. Setelah `git pull`, jalankan lagi `bash deploy/deploy.sh`.

Jangan jalankan `backend/server_backend`: itu binary lama yang punya celah keamanan.

## Kontributor kampus

Pembaca mendaftar di `/kontributor`. Admin memutuskan di Dashboard → Kontributor. Setelah disetujui, akun itu langsung bisa menulis, dan tulisannya menunggu persetujuan editor atau admin. Peringkat bulanan menghitung berita kontributor yang terbit pada bulan itu (WIB). Pengumuman sayembara diisi di halaman dashboard yang sama. Spanduknya dipasang dengan `node backend/tools/pasang-iklan.mjs deploy/iklan/kontributor`.

## Perkakas (`backend/tools/`)

| File | Guna |
|---|---|
| `import-wp.php` | Impor dari dump WordPress ke MySQL |
| `export-seed.php` | Membuat ulang `berita.json.gz` (hanya berita terbit) |
| `pasang-iklan.mjs` | Memasang paket iklan dari `deploy/iklan/<folder>` |
| `pasang-berita.mjs` | Menerbitkan paket berita dari `deploy/berita/<folder>`; `--ganti` untuk memperbarui |
| `check-images.mjs` | Memeriksa semua berita dan gambar dari backend yang menyala |
| `smoke-test.mjs` | Menguji seluruh fitur API; hanya untuk localhost, bukan database produksi |
| `e2e-forms.mjs` | Mengisi semua form lewat Chrome; hanya untuk server uji |

Mematikan pemuatan arsip otomatis: `SEED_NEWS=false`.
