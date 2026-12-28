package bookfiles

import (
	"net/http"
	"os"
	"path/filepath"
)

// ServeDownload sends a file selected by the store. A zipped FB2 remains
// compressed, so the attachment name and media type must describe its bytes.
func ServeDownload(w http.ResponseWriter, r *http.Request, path string) {
	file, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || (filepath.Ext(path) != ".fb2" && filepath.Ext(path) != ".epub") {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	mime, name := "application/epub+zip", "book.epub"
	if filepath.Ext(path) == ".fb2" {
		mime, name = "application/x-fictionbook+xml", "book.fb2"
		var header [4]byte
		if _, err := file.ReadAt(header[:], 0); err == nil && string(header[:]) == "PK\x03\x04" {
			mime, name = "application/zip", "book.fb2.zip"
		}
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	http.ServeContent(w, r, name, info.ModTime(), file)
}
