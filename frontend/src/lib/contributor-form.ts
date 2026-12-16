/** Formulir pendaftaran kontributor (/kontributor): akun baru + pendaftaran dalam satu kali kirim, dan status pendaftaran. */
import { el, errorText, formatDate, getJSON, sendJSON } from './client';
import { getSessionUser, STAFF_ROLES, type SessionUser } from './session';

const form = el('apply') as HTMLFormElement;
const btn = el('apply-btn') as HTMLButtonElement;
const field = (name: string) => form.elements.namedItem(name) as HTMLInputElement;
const value = (name: string) => (field(name)?.value || '').trim();
let me: SessionUser | null = null;

// Isian (tanpa password) disimpan selama tab terbuka: tidak hilang saat pindah ke halaman masuk
const DRAFT = 'kontributor-isian';
const APPLY = ['kind', 'campus', 'unit', 'phone', 'reason', 'sampleUrl'];
const SAVED = [...APPLY, 'name', 'email'];
const pick = (keys: string[]) => Object.fromEntries(keys.map((k) => [k, value(k)]));
function fill(data: Record<string, string>) {
  for (const k of SAVED) if (data[k] && field(k)) field(k).value = data[k];
}
try { fill(JSON.parse(sessionStorage.getItem(DRAFT) || '{}')); } catch {}
form.addEventListener('input', (e) => {
  (e.target as HTMLElement).closest('.bad')?.classList.remove('bad');
  try { sessionStorage.setItem(DRAFT, JSON.stringify(pick(SAVED))); } catch {}
});

el('pw-eye').addEventListener('click', () => {
  const show = field('password').type === 'password';
  field('password').type = show ? 'text' : 'password';
  el('pw-eye').classList.toggle('shown', show);
  el('pw-eye').setAttribute('aria-label', show ? 'Sembunyikan password' : 'Tampilkan password');
});

function setMe(user: SessionUser | null) {
  me = user;
  el('account-new').hidden = !!user;
  el('account-me').hidden = !user;
  if (user) {
    el('me-name').textContent = user.name;
    el('me-email').textContent = user.email;
  }
}

// ---------- status pendaftaran ----------
interface View {
  tag: string; tone: 'ok' | 'wait' | 'no'; title: string; text: string; note?: string;
  actions: Array<[label: string, go: string | (() => void), cls: string]>;
}
function showStatus(v: View) {
  el('status').dataset.tone = v.tone;
  el('status-tag').textContent = v.tag;
  el('status-title').textContent = v.title;
  el('status-text').textContent = v.text;
  el('status-note').hidden = !v.note;
  el('status-note').textContent = v.note || '';
  el('status-act').replaceChildren(...v.actions.map(([label, go, cls]) => {
    const a = document.createElement(typeof go === 'string' ? 'a' : 'button');
    a.className = `btn ${cls}`;
    a.textContent = label;
    if (typeof go === 'string') (a as HTMLAnchorElement).href = go;
    else { (a as HTMLButtonElement).type = 'button'; a.addEventListener('click', go); }
    return a;
  }));
  el('status').hidden = false;
  form.hidden = true;
  el('hero-cta').textContent = v.tone === 'ok' ? 'Mulai menulis' : 'Lihat status pendaftaran';
}

function editAgain(app: any, lead: string) {
  fill(app);
  if (app.phone) field('phone').value = `+${app.phone}`;
  el('status').hidden = true;
  form.hidden = false;
  el('form-lead').textContent = lead;
  el('daftar').scrollIntoView({ block: 'start' });
}

function render(info: any) {
  const app = info.application;
  if (info.canWrite) {
    showStatus({
      tag: 'Akun aktif', tone: 'ok', title: 'Anda sudah bisa menulis berita',
      text: 'Tulis berita kampus Anda di dashboard, lalu kirim. Redaksi memeriksa tulisan kontributor sebelum terbit.',
      actions: [['Tulis berita', '/dashboard/news/create', 'main'], ['Buka dashboard', '/dashboard', 'line']],
    });
  } else if (app?.status === 'baru') {
    showStatus({
      tag: 'Menunggu persetujuan', tone: 'wait', title: 'Pendaftaran Anda sudah kami terima',
      text: `Dikirim ${formatDate(app.appliedAt, { day: 'numeric', month: 'long', year: 'numeric' })} untuk ${app.campus}. Kabarnya masuk ke Kotak Masuk akun Anda, atau kami hubungi lewat WhatsApp +${app.phone}.`,
      actions: [['Perbaiki isian', () => editAgain(app, 'Perbaiki isian yang keliru, lalu kirim lagi.'), 'line'], ['Kembali ke beranda', '/', 'line']],
    });
  } else if (app?.status === 'ditolak') {
    showStatus({
      tag: 'Belum diterima', tone: 'no', title: 'Pendaftaran belum bisa kami terima', text: 'Catatan dari redaksi:', note: app.note,
      actions: [['Perbaiki dan daftar lagi', () => editAgain(app, 'Perbaiki isian sesuai catatan redaksi, lalu kirim lagi.'), 'main']],
    });
  }
}
const refresh = () => getJSON('/contributors/me').then(render);

getSessionUser().then((user) => {
  setMe(user);
  if (!user) return;
  if (STAFF_ROLES.includes(user.role)) render({ canWrite: true });
  else refresh().catch(() => {});
});

// ---------- kirim ----------
function fail(message: string, name?: string) {
  const box = el('form-error') as HTMLElement;
  box.textContent = message;
  box.hidden = false;
  form.querySelectorAll('.bad').forEach((n) => n.classList.remove('bad'));
  if (!name) return box.scrollIntoView({ block: 'center' });
  const input = form.querySelector<HTMLInputElement>(`[name="${name}"]`)!;
  const group = input.closest<HTMLElement>('.f, fieldset')!;
  group.classList.add('bad');
  // pesan tampil tepat di bawah kolom yang salah, tidak jauh di bawah formulir
  group.append(box);
  input.focus({ preventScroll: true });
  group.scrollIntoView({ block: 'center' });
}

/** Diperiksa di sini lebih dulu supaya akun tidak terlanjur dibuat untuk isian yang belum lengkap. */
function firstProblem(): [message: string, field: string] | null {
  if (!value('kind')) return ['Pilih dulu Anda mendaftar sebagai apa.', 'kind'];
  if (value('campus').length < 3) return ['Isi nama kampus Anda.', 'campus'];
  const raw = value('phone');
  const digits = raw.replace(/\D/g, '').replace(/^(62)?0+/, '$1');
  const foreign = raw.startsWith('+') && !raw.startsWith('+62');
  if (!/^[0-9+()\-.\s]+$/.test(raw) || !(foreign ? /^\d{9,15}$/ : /^(62)?8\d{8,12}$/).test(digits)) {
    return ['Isi nomor WhatsApp yang aktif, misalnya 0812 3456 7890.', 'phone'];
  }
  const sample = value('sampleUrl');
  if (sample && !/^https?:\/\/\S+$/i.test(sample)) {
    if (!/^[\w-]+(\.[\w-]+)+(\/\S*)?$/.test(sample)) return ['Tautan contoh tulisan belum benar.', 'sampleUrl'];
    field('sampleUrl').value = `https://${sample}`;
  }
  if (me) return null;
  if (value('name').length < 2) return ['Isi nama lengkap Anda.', 'name'];
  if (!/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value('email'))) return ['Isi alamat email yang benar.', 'email'];
  if (field('password').value.length < 6) return ['Password minimal 6 karakter.', 'password'];
  return null;
}

form.addEventListener('submit', async (e) => {
  e.preventDefault();
  if (btn.disabled) return;
  el('form-error').hidden = true;
  btn.before(el('form-error'));
  const problem = firstProblem();
  if (problem) return fail(...problem);
  btn.disabled = true;
  btn.textContent = 'Mengirim...';
  try {
    const guest = !me;
    if (guest) {
      const reg = await sendJSON('/auth/register', 'POST', { name: value('name'), email: value('email'), password: field('password').value });
      if (reg.status === 409) return fail('Email ini sudah punya akun. Tekan "Masuk dulu" di atas, lalu kirim lagi. Isian Anda tidak hilang.', 'email');
      if (!reg.ok) return fail(await errorText(reg, 'Akun belum bisa dibuat. Coba lagi.'));
      setMe((await reg.json()).user);
    }
    const res = await sendJSON('/contributors/apply', 'POST', pick(APPLY));
    if (!res.ok) return fail(await errorText(res, 'Pendaftaran belum terkirim. Coba lagi.'));
    try { sessionStorage.removeItem(DRAFT); } catch {}
    if (guest) {
      // akun baru dibuat: muat ulang supaya tombol akun di atas halaman ikut berubah
      location.hash = 'daftar';
      return location.reload();
    }
    await refresh();
    el('status').focus({ preventScroll: true });
    el('daftar').scrollIntoView({ block: 'start' });
  } catch {
    fail('Server tidak dapat dihubungi. Periksa koneksi internet Anda, lalu coba lagi.');
  } finally {
    btn.disabled = false;
    btn.textContent = 'Kirim pendaftaran';
  }
});

export {};
