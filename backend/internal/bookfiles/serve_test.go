package bookfiles

import (
	"bytes"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func checkDownload(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	ServeDownload(rec, httptest.NewRequest(http.MethodGet, "/download/1", nil), path)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), data) {
		t.Fatalf("download HTTP %d, got %d bytes, expected %d identical bytes", rec.Code, rec.Body.Len(), len(data))
	}
	wantName, wantType := "book.epub", "application/epub+zip"
	if filepath.Ext(path) == ".fb2" {
		if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
			wantName, wantType = "book.fb2.zip", "application/zip"
		} else {
			wantName, wantType = "book.fb2", "application/x-fictionbook+xml"
		}
	}
	kind, params, err := mime.ParseMediaType(rec.Header().Get("Content-Disposition"))
	if err != nil || kind != "attachment" || params["filename"] != wantName || rec.Header().Get("Content-Type") != wantType {
		t.Fatalf("incorrect attachment headers: %v", rec.Header())
	}
	return wantName
}

func TestDownloadHeadersAndBytes(t *testing.T) {
	dir := t.TempDir()
	for name, data := range map[string]string{
		"42.fb2": fb2("Рассказ"), "18.fb2": "PK\x03\x04compressed", "19.epub": "PK\x03\x04epub",
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		checkDownload(t, path)
	}
}
