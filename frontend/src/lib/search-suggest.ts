/**
 * Saran pencarian saat mengetik (input dengan atribut data-suggest).
 * Server (GET /api/search/suggest) melengkapi kata yang sedang diketik dari kosakata judul & tag,
 * hanya menyarankan kalimat yang benar-benar menemukan berita, mengoreksi salah ketik ("Maksud Anda"),
 * dan mengirim beberapa berita teratas untuk langsung dibuka.
 * Keyboard: ↓/↑ memilih, Enter membuka pilihan, Esc menutup.
 */
import { API_BASE } from "./config";
import { FALLBACK_IMAGE, assetUrl } from "./news";

interface Suggestion { text: string; count: number }
interface SuggestArticle { id: number; slug: string; title: string; imageUrl: string; category: string }
interface SuggestResult { queries: Suggestion[]; articles: SuggestArticle[]; corrected: string }

const DELAY = 180;
const cache = new Map<string, SuggestResult>();
let uid = 0;

function attach(input: HTMLInputElement) {
  const form = input.form;
  const id = `ss-${++uid}`;
  const box = document.createElement("div");
  box.className = "ss-box";
  box.id = id;
  box.setAttribute("role", "listbox");
  box.setAttribute("aria-label", "Saran pencarian");
  box.hidden = true;
  document.body.append(box);

  input.setAttribute("role", "combobox");
  input.setAttribute("aria-autocomplete", "list");
  input.setAttribute("aria-controls", id);
  input.setAttribute("aria-expanded", "false");
  input.autocomplete = "off";

  let timer = 0;
  let ctrl: AbortController | null = null;
  let options: HTMLElement[] = [];
  let active = -1;
  let shownFor = "";

  const place = () => {
    const r = input.getBoundingClientRect();
    box.style.left = `${Math.max(8, r.left)}px`;
    box.style.top = `${r.bottom + 6}px`;
    box.style.width = `${Math.min(Math.max(r.width, 300), window.innerWidth - 16)}px`;
  };
  const close = () => {
    box.hidden = true;
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-activedescendant");
    active = -1;
  };
  const setActive = (i: number) => {
    options.forEach((o, k) => o.setAttribute("aria-selected", String(k === i)));
    active = i;
    if (i >= 0 && options[i]) {
      input.setAttribute("aria-activedescendant", options[i].id);
      options[i].scrollIntoView({ block: "nearest" });
    } else input.removeAttribute("aria-activedescendant");
  };
  const searchFor = (text: string) => {
    input.value = text;
    close();
    if (form) form.requestSubmit ? form.requestSubmit() : form.submit();
    else location.href = `/cari?q=${encodeURIComponent(text)}`;
  };

  function option(cls: string, onPick: () => void, ...children: (Node | string)[]) {
    const el = document.createElement("div");
    el.className = `ss-opt ${cls}`;
    el.id = `${id}-o${options.length}`;
    el.setAttribute("role", "option");
    el.setAttribute("aria-selected", "false");
    el.append(...children);
    el.addEventListener("click", onPick);
    (el as any)._pick = onPick;
    options.push(el);
    return el;
  }
  function span(cls: string, text: string) {
    const s = document.createElement("span");
    s.className = cls;
    s.textContent = text;
    return s;
  }
  function heading(text: string) {
    const h = document.createElement("div");
    h.className = "ss-head";
    h.textContent = text;
    return h;
  }

  function render(q: string, data: SuggestResult) {
    options = [];
    active = -1;
    const parts: Node[] = [];
    const typed = q.trim().toLowerCase();
    // "Maksud Anda": ketikan salah eja dan tidak ada saran yang diawali ketikan itu
    const corrected = (data.corrected || "").trim();
    if (corrected && corrected.toLowerCase() !== typed && !data.queries.some((s) => s.text.startsWith(typed))) {
      parts.push(option("ss-fix", () => searchFor(corrected), span("ss-fix-label", "Maksud Anda:"), span("ss-fix-text", corrected)));
    }
    const queries = data.queries.filter((s) => s.text !== corrected || !parts.length);
    if (queries.length) {
      parts.push(heading("Saran pencarian"));
      for (const s of queries) {
        const text = document.createElement("span");
        text.className = "ss-q";
        // bagian yang sudah diketik tampil biasa, pelengkapnya tebal
        if (s.text.startsWith(typed)) {
          text.append(typed, Object.assign(document.createElement("b"), { textContent: s.text.slice(typed.length) }));
        } else text.textContent = s.text;
        parts.push(option("ss-query", () => searchFor(s.text), span("ss-icon", "⌕"), text, span("ss-count", `${s.count.toLocaleString("id-ID")} berita`)));
      }
    }
    if (data.articles.length) {
      parts.push(heading("Berita"));
      for (const a of data.articles) {
        const link = document.createElement("a");
        link.href = `/berita/${a.slug}`;
        link.className = "ss-art-link";
        link.tabIndex = -1;
        const img = document.createElement("img");
        img.src = assetUrl(a.imageUrl) || FALLBACK_IMAGE;
        img.alt = "";
        img.loading = "lazy";
        img.onerror = () => img.remove();
        const body = document.createElement("span");
        body.className = "ss-art-body";
        body.append(span("ss-art-title", a.title));
        if (a.category) body.append(span("ss-art-cat", a.category));
        link.append(img, body);
        parts.push(option("ss-article", () => { close(); location.href = link.href; }, link));
      }
    }
    parts.push(option("ss-all", () => searchFor(q.trim()), `Cari semua berita untuk “${q.trim()}” ↵`));
    box.replaceChildren(...parts);
    shownFor = q;
    place();
    box.hidden = false;
    input.setAttribute("aria-expanded", "true");
  }

  async function update() {
    const q = input.value;
    if (q.trim().length < 2) {
      close();
      return;
    }
    if (q === shownFor && !box.hidden) return;
    const key = q.toLowerCase();
    let data = cache.get(key);
    if (!data) {
      ctrl?.abort();
      ctrl = new AbortController();
      try {
        const res = await fetch(`${API_BASE}/search/suggest?q=${encodeURIComponent(q)}`, { signal: ctrl.signal });
        if (!res.ok) return;
        data = (await res.json()) as SuggestResult;
        if (cache.size > 100) cache.clear();
        cache.set(key, data);
      } catch {
        return;
      }
    }
    if (input.value !== q || document.activeElement !== input) return; // ketikan sudah berubah
    if (!data.queries.length && !data.articles.length && !data.corrected) {
      close();
      return;
    }
    render(q, data);
  }

  input.addEventListener("input", () => {
    clearTimeout(timer);
    timer = window.setTimeout(update, DELAY);
  });
  input.addEventListener("focus", () => {
    if (input.value.trim().length >= 2) update();
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Escape") {
      if (!box.hidden) {
        e.preventDefault();
        e.stopPropagation();
        close();
      }
      return;
    }
    if (box.hidden || !options.length) {
      if (e.key === "ArrowDown" && input.value.trim().length >= 2) {
        e.preventDefault();
        shownFor = "";
        update();
      }
      return;
    }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      const n = options.length;
      setActive(e.key === "ArrowDown" ? (active + 1) % n : (active - 1 + n) % n);
    } else if (e.key === "Enter" && active >= 0) {
      e.preventDefault();
      (options[active] as any)._pick();
    } else if (e.key === "Tab") close();
  });
  // klik pada kotak saran tidak boleh membuat input kehilangan fokus lebih dulu
  box.addEventListener("mousedown", (e) => e.preventDefault());
  input.addEventListener("blur", () => setTimeout(close, 120));
  form?.addEventListener("submit", close);
  window.addEventListener("resize", () => !box.hidden && place());
  window.addEventListener("scroll", () => !box.hidden && place(), { passive: true });
}

function init() {
  document.querySelectorAll<HTMLInputElement>("input[data-suggest]").forEach((el) => {
    if (!el.dataset.suggestReady) {
      el.dataset.suggestReady = "1";
      attach(el);
    }
  });
}

if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", init);
else init();
