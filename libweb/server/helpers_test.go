package server

import (
	"bytes"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"
)

func TestSavePartKeepsBytesAsSent(t *testing.T) {
	sent := []byte{0x1f, 0x8b, 'n', 'o', 't', ' ', 'g', 'z'}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, err := w.CreateFormFile("files", "a.jpg")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(sent)
	_ = w.Close()
	part, err := multipart.NewReader(&body, w.Boundary()).NextPart()
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "a.jpg")
	if err := savePart(part, dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); !bytes.Equal(got, sent) {
		t.Fatalf("stored %q", got)
	}
}
