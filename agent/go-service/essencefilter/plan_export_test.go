package essencefilter

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func TestWritePlanRecommendHTMLFile(t *testing.T) {
	const previous = "<section>Previous recommendations</section>"
	const fragment = "<section>Current recommendations</section>"
	path := filepath.Join(t.TempDir(), "debug", "record", "EssencePlan.html")
	synctest.Test(t, func(t *testing.T) {
		if err := writePlanRecommendHTMLFile(path, previous); err != nil {
			t.Fatal(err)
		}
		// Advance the virtual clock between exports and again before reopening the file.
		time.Sleep(time.Second)
		wantTime := time.Now().Format(time.DateTime)
		if err := writePlanRecommendHTMLFile(path, fragment); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)

		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		document := string(data)
		if !strings.Contains(document, fragment) || strings.Contains(document, previous) {
			t.Fatalf("export did not replace the previous recommendations: %s", document)
		}
		_, body, _ := strings.Cut(document, "<body>")
		dateText := regexp.MustCompile(`>[^<>]*` + regexp.QuoteMeta(wantTime) + `[^<>]*<`)
		if !dateText.MatchString(">" + body) {
			t.Fatalf("exported HTML is missing local generation time %q in body text: %s", wantTime, body)
		}
	})
}
