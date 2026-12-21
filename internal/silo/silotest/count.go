package silotest

import "encoding/json"

// CheckLibraryCount checks the Android library header. The app asks for
// one title in CatalogRepository.libraryCount (shared repository/
// CatalogRepository.kt) and keeps the total unless total_exact is false.
// With Browse filters active, headerCount uses the filtered page's
// total under the same rule (androidApp ui/screens/libraries/
// LibrariesScreen.kt).
// An exact total must equal the number of titles listed across all
// pages in that scope. Otherwise the header shows the library kind.
func CheckLibraryCount(page []byte, titles int) error {
	var doc object
	if err := json.Unmarshal(page, &doc); err != nil {
		return err
	}
	c := &checker{}
	c.has(doc, "page", map[string]string{"total": "i", "total_exact": "b"})
	total, _ := doc["total"].(float64)
	if doc["total_exact"] == true && int(total) != titles {
		c.fail("total %v marked exact, for %d titles", total, titles)
	}
	return c.err()
}
