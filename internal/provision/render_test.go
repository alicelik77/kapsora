package provision

import (
	"bytes"
	"testing"
	"time"
)

func TestRenderPDFTurkishAndLongFields(t *testing.T) {
	s := Snapshot{ArtifactID: "artifact", Revision: 1, GeneratedAt: time.Date(2026, 11, 11, 10, 0, 0, 0, time.UTC), RequestReference: "Çiğdem Şule İpek Özğür " + string(bytes.Repeat([]byte("uzun "), 120)), TemplateVersion: 1}
	pdf, err := RenderPDF(s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatal("renderer did not produce a PDF")
	}
	if len(pdf) < 5000 {
		t.Fatalf("PDF too small: %d", len(pdf))
	}
	again, err := RenderPDF(s)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(pdf, again) {
		t.Fatal("same immutable snapshot rendered different PDF bytes")
	}
}
