package detect

import (
	"math"
	"os"
	"testing"
)

// writeBytes creates a file with an exact size so byte-share assertions
// are deterministic.
func writeBytes(t *testing.T, dir, name string, size int64) {
	t.Helper()
	p := write(t, dir, name, "")
	f, err := os.OpenFile(p, os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
}

func TestLanguagesShareOfBytes(t *testing.T) {
	dir := t.TempDir()
	writeBytes(t, dir, "main.ts", 900)   // typescript
	writeBytes(t, dir, "style.css", 90)  // css
	writeBytes(t, dir, "index.html", 10) // html
	// not source: must not be counted in the total
	writeBytes(t, dir, "README.md", 50000)
	writeBytes(t, dir, "logo.png", 50000)
	// dependency directory: must be skipped entirely
	writeBytes(t, dir, "node_modules/pkg/index.js", 999999)

	got := Languages(dir)
	if len(got) != 3 {
		t.Fatalf("Languages = %+v, want 3 entries", got)
	}
	if got[0].Lang != "typescript" || got[0].Pct != 90 {
		t.Errorf("dominant = %+v, want typescript 90%%", got[0])
	}
	if got[1].Lang != "css" || got[1].Pct != 9 {
		t.Errorf("second = %+v, want css 9%%", got[1])
	}
	if got[2].Lang != "html" || got[2].Pct != 1 {
		t.Errorf("third = %+v, want html 1%%", got[2])
	}
	var sum float64
	for _, s := range got {
		sum += s.Pct
	}
	if math.Abs(sum-100) > 0.01 {
		t.Errorf("percentages sum to %v, want 100", sum)
	}
}

func TestLanguagesSortedLargestFirst(t *testing.T) {
	dir := t.TempDir()
	writeBytes(t, dir, "tiny.go", 10)
	writeBytes(t, dir, "big.go", 1000)
	got := Languages(dir)
	if len(got) != 1 {
		t.Fatalf("Languages = %+v, want one language", got)
	}
	if got[0].Lang != "go" || got[0].Bytes != 1010 {
		t.Errorf("got %+v, want go/1010 bytes", got[0])
	}
}

func TestLanguagesEmptyDir(t *testing.T) {
	if got := Languages(t.TempDir()); got != nil {
		t.Errorf("Languages(empty) = %+v, want nil", got)
	}
}

func TestDetectIncludesLanguages(t *testing.T) {
	dir := t.TempDir()
	writeBytes(t, dir, "main.go", 800)
	writeBytes(t, dir, "style.css", 200)
	r := Detect(dir)
	if len(r.Languages) == 0 {
		t.Fatal("Detect did not report languages")
	}
	if r.Languages[0].Lang != "go" {
		t.Errorf("dominant language = %q, want go", r.Languages[0].Lang)
	}
}
