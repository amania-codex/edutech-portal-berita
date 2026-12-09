package nlp

import (
	"strings"
	"testing"
)

func suggestDocs() []SearchDoc {
	return []SearchDoc{
		{ID: 1, Title: "Banjir bandang terjang desa", Tags: "banjir", Text: "Warga mengungsi karena banjir."},
		{ID: 2, Title: "Bantuan untuk korban banjir", Tags: "banjir, bantuan", Text: "Bantuan disalurkan relawan banjir."},
		{ID: 3, Title: "Bantuan beasiswa pendidikan", Tags: "beasiswa", Text: "Bantuan pendidikan untuk siswa."},
		{ID: 4, Title: "Pendidikan karakter di sekolah", Tags: "pendidikan", Text: "Pendidikan karakter menurut guru."},
		{ID: 5, Title: "Lomba pramuka penggalang", Tags: "pramuka", Text: "Pramuka mengikuti lomba."},
	}
}

func texts(s []Suggestion) []string {
	out := make([]string, len(s))
	for i, x := range s {
		out[i] = x.Text
	}
	return out
}

func TestSuggestMelengkapiKata(t *testing.T) {
	idx := BuildSearchIndex(suggestDocs())
	got := idx.Suggest("pendi", 5)
	if len(got) == 0 || got[0].Text != "pendidikan" || got[0].Count < 2 {
		t.Fatalf("pendi → %+v", got)
	}
	// kata terakhir sudah selesai (diakhiri spasi) atau terlalu pendek → tidak ada saran
	if s := idx.Suggest("pendidikan ", 5); len(s) != 0 {
		t.Fatalf("diakhiri spasi → %+v", s)
	}
	if s := idx.Suggest("p", 5); len(s) != 0 {
		t.Fatalf("satu huruf → %+v", s)
	}
}

func TestSuggestFrasaJudulDidahulukan(t *testing.T) {
	idx := BuildSearchIndex(suggestDocs())
	got := texts(idx.Suggest("banjir ba", 5))
	if len(got) == 0 || got[0] != "banjir bandang" {
		t.Fatalf("banjir ba → %v, ingin 'banjir bandang' paling atas", got)
	}
	for _, s := range got {
		if s == "banjir banjir" {
			t.Fatalf("kata yang sudah diketik tidak boleh disarankan lagi: %v", got)
		}
		// setiap saran harus benar-benar menemukan berita
		if len(idx.Search(s, 0).IDs) == 0 {
			t.Fatalf("saran %q tidak menemukan berita", s)
		}
	}
}

func TestSuggestSalahKetik(t *testing.T) {
	idx := BuildSearchIndex(suggestDocs())
	got := texts(idx.Suggest("pendidkan", 5))
	if len(got) != 1 || got[0] != "pendidikan" {
		t.Fatalf("pendidkan → %v", got)
	}
	// kata tanpa padanan sama sekali → kosong, bukan saran ngawur
	if s := idx.Suggest("zzqx", 5); len(s) != 0 {
		t.Fatalf("zzqx → %+v", s)
	}
}

func TestSuggestTanpaDuplikatAkar(t *testing.T) {
	idx := BuildSearchIndex(suggestDocs())
	seen := map[string]bool{}
	for _, s := range idx.Suggest("ba", 10) {
		last := s.Text[strings.LastIndex(s.Text, " ")+1:]
		st := Stem(last)
		if seen[st] {
			t.Fatalf("akar %q muncul dua kali", st)
		}
		seen[st] = true
	}
}
