/**
 * Tombol bagikan di browser: salin tautan (button[data-share="copy"]) dan
 * "Kirim foto + teks" (#share-photo). Tautan WhatsApp/Facebook/X sudah jadi dari server.
 */
function flash(btn: HTMLElement, text: string, done = true) {
  const label = btn.querySelector('span');
  btn.dataset.label ??= label?.textContent || '';
  btn.classList.toggle('copied', done);
  if (label) label.textContent = text;
  window.clearTimeout(Number(btn.dataset.timer));
  btn.dataset.timer = String(window.setTimeout(() => {
    btn.classList.remove('copied');
    if (label) label.textContent = btn.dataset.label || '';
  }, 2500));
}

export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    // browser dalam aplikasi (mis. dibuka dari Instagram) sering menolak cara di atas
    const box = document.createElement('textarea');
    box.value = text;
    box.style.cssText = 'position:fixed;opacity:0';
    document.body.append(box);
    box.select();
    const ok = document.execCommand('copy');
    box.remove();
    return ok;
  }
}

/** Membuka menu bagikan HP dengan fotonya langsung terlampir; hanya tampil di HP yang browsernya bisa mengirim berkas. */
function setupPhoto(btn: HTMLButtonElement) {
  if (!matchMedia('(pointer: coarse)').matches) return;
  const name = btn.dataset.name || 'berita.jpg';
  if (!navigator.canShare?.({ files: [new File(['x'], name, { type: 'image/jpeg' })] })) return;
  let file: Promise<File> | null = null;
  const load = () => (file ??= fetch(btn.dataset.src!).then(async (res) => {
    if (!res.ok) throw new Error(String(res.status));
    const blob = await res.blob();
    return new File([blob], blob.type === 'image/png' ? name.replace(/jpg$/, 'png') : name, { type: blob.type });
  }).catch((err) => { file = null; throw err; }));
  btn.hidden = false;
  // foto disiapkan saat tombolnya mulai terlihat, supaya menu langsung terbuka ketika diketuk
  new IntersectionObserver((entries, io) => {
    if (!entries.some((e) => e.isIntersecting)) return;
    io.disconnect();
    load().catch(() => {});
  }).observe(btn);
  btn.addEventListener('click', async () => {
    try {
      const files = [await load()];
      await navigator.share({ files, text: btn.dataset.text });
    } catch (err) {
      const why = (err as Error).name;
      if (why === 'AbortError') return; // pembaca menutup menu bagikan
      // izin membuka menu habis selagi foto diunduh: foto sudah siap, cukup ketuk lagi
      flash(btn, why === 'NotAllowedError' ? 'Foto siap, ketuk lagi' : 'Foto gagal dimuat', false);
    }
  });
}

export function setupShare() {
  document.querySelectorAll<HTMLButtonElement>('button[data-share="copy"]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const ok = await copyText(btn.dataset.url || location.href);
      flash(btn, ok ? 'Tautan tersalin' : 'Gagal menyalin', ok);
    });
  });
  const photo = document.getElementById('share-photo') as HTMLButtonElement | null;
  if (photo) setupPhoto(photo);
}
