package iptv

import "testing"

// A merged channel shows its entries' name without the list's country
// prefix, quality tags and the separators they leave, but keeps the
// brackets that belong to its name.
func TestMergedNamesKeepTheirOwnBrackets(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"FR| ZEB ONE (PRIME) FHD": "ZEB ONE (PRIME)",
		"FR| ORBE+CINEMA(S) HD":   "ORBE+CINEMA(S)",
		"FR| QUILL [VF] HD":       "QUILL [VF]",
		"FR| LUMO (FHD)":          "LUMO",
		"FR| TAC ( HD":            "TAC",
		"FR| PIF (BACKUP) HD":     "PIF",
		"FR| ZEB ONE - HD":        "ZEB ONE",
		"[HD] ORBE":               "ORBE",
		"FR: (":                   "FR: (",
	} {
		if got := cleanName(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestFoldNameKeepsStoredSearchKeys(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		" Œil & CÆSAR · Straße ":    "oeil and caesar strasse",
		"VÉLO, e\u0301cole & l’été": "velo ecole and lete",
		"Fluﬀy ＆ Ｆｉｌｍ ②":            "fluffy film 2",
		"O'Neil\tМОРЕ / 海の声":        "oneil море 海の声",
		"  — ' \u0301 ":             "",
	} {
		if got := FoldName(name); got != want {
			t.Errorf("FoldName(%q) = %q, want %q", name, got, want)
		}
	}
}
