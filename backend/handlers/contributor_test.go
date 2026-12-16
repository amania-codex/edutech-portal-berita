package handlers

import "testing"

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"0812 3456 7890":       "6281234567890",
		"812-3456-7890":        "6281234567890",
		"+62 812 3456 7890":    "6281234567890",
		"6281234567890":        "6281234567890",
		"+62 0812 3456 7890":   "6281234567890",
		"+60 12-345 6789":      "60123456789",
		"0281 641000":          "", // telepon rumah, bukan WhatsApp
		"0812":                 "",
		"abc081234567890":      "",
		"":                     "",
		"08123456789012345678": "",
	} {
		if got := normalizePhone(in); got != want {
			t.Errorf("normalizePhone(%q) = %q, seharusnya %q", in, got, want)
		}
	}
}

func TestMonthRange(t *testing.T) {
	from, to, err := monthRange("2026-12")
	if err != nil || from.Format("2006-01-02 15:04 -0700") != "2026-12-01 00:00 +0700" || to.Format("2006-01-02") != "2027-01-01" {
		t.Errorf("monthRange salah: %v – %v (%v)", from, to, err)
	}
	if _, _, err := monthRange("12-2026"); err == nil {
		t.Error("format bulan yang salah seharusnya ditolak")
	}
}
