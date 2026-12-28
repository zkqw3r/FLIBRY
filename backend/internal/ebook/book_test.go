package ebook

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func archiveData(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func tempBook(t *testing.T, data []byte) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "temp")
	if err := os.WriteFile(name, data, 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestFB2NestedAndShort(t *testing.T) {
	const sample = `<FictionBook xmlns="urn:book">
	<description>skip</description>
	<body><section><title><p>Часть I</p></title><p>Пролог</p>
	<section><title><p>Глава &amp; 1</p></title><p>Мир <emphasis>книг</emphasis>.</p><p>Ещё.</p></section>
	<section><p>Конец</p></section></section></body><binary>skip</binary></FictionBook>`
	for _, data := range [][]byte{[]byte(sample), archiveData(t, map[string]string{"old/BOOK.FB2": sample})} {
		book, err := Parse(tempBook(t, data), ".fb2")
		if err != nil {
			t.Fatal(err)
		}
		if len(book.Chapters) != 3 {
			t.Fatalf("chapters: %+v", book.Chapters)
		}
		for i, want := range []string{"Пролог", "Мир книг.\nЕщё.", "Конец"} {
			ch := book.Chapters[i]
			if ch.Index != i+1 || ch.Content != want {
				t.Errorf("chapter %d: %+v", i, ch)
			}
		}
		if book.Chapters[1].Title != "Глава & 1" {
			t.Error(book.Chapters[1].Title)
		}
	}
}

func TestFB2LegacyEncodingAndNoSections(t *testing.T) {
	data := []byte("<?xml version=\"1.0\" encoding=\"windows-1251\"?><FictionBook><body><p>\xcc\xe8\xf0</p></body></FictionBook>")
	b, err := Parse(tempBook(t, data), ".fb2")
	if err != nil || b.Chapters[0].Content != "Мир" {
		t.Fatalf("%+v %v", b, err)
	}
}

func TestEPUBReadingOrder(t *testing.T) {
	data := archiveData(t, map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="Book/main.opf"/></rootfiles></container>`,
		"Book/main.opf": `<package><manifest>
			<item id="a" href="a.xhtml" media-type="application/xhtml+xml"/>
			<item id="b" href="z%202.xhtml" media-type="application/xhtml+xml"/>
			</manifest><spine><itemref idref="b"/><itemref idref="a"/></spine></package>`,
		"Book/z 2.xhtml": `<html><head><title>skip</title></head><body><h1>Начало</h1><p>Один &amp; два</p><script>skip</script><h2>II</h2><p>Три</p></body></html>`,
		"Book/a.xhtml":   `<html><body><p>Последняя</p></body></html>`,
		"Book/nav.xhtml": `<p>skip</p>`,
	})
	b, err := Parse(tempBook(t, data), ".epub")
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Chapters) != 3 {
		t.Fatalf("%+v", b)
	}
	for i, want := range []string{"Один & два", "Три", "Последняя"} {
		if ch := b.Chapters[i]; ch.Content != want || ch.Index != i+1 {
			t.Errorf("got %+v", ch)
		}
	}
}

func TestInvalidBooks(t *testing.T) {
	for _, data := range []string{"", "<html>Unavailable</html>", "<FictionBook><body>", "<FictionBook><description>No</description></FictionBook>"} {
		if _, err := Parse(tempBook(t, []byte(data)), ".fb2"); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
}

func TestArchiveBudgetIsCumulative(t *testing.T) {
	data := archiveData(t, map[string]string{"one": "123", "two": "456"})
	a, err := openArchive(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	a.remaining = 5
	if _, err := a.read("one", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := a.read("two", 5); err == nil {
		t.Error("expected total limit")
	}
}

func TestUnicodeTitle(t *testing.T) {
	var b Book
	if err := b.add("A"+strings.Repeat("я", 150), "text"); err != nil {
		t.Fatal(err)
	}
	if title := b.Chapters[0].Title; !utf8.ValidString(title) || utf8.RuneCountInString(title) != 101 {
		t.Error(title)
	}
}

func TestDetectEPUBBehindGenericLink(t *testing.T) {
	data := archiveData(t, map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="main.opf"/></rootfiles></container>`,
		"main.opf":               `<package><manifest><item id="a" href="a.xhtml"/></manifest><spine><itemref idref="a"/></spine></package>`,
		"a.xhtml":                "<p>Каштанка</p>",
	})
	p := tempBook(t, data)
	b, format, err := ParseDownload(p, ".download")
	if err != nil || format != ".epub" || b.Chapters[0].Content != "Каштанка" {
		t.Fatalf("format %q, err=%v book=%+v", format, err, b)
	}
	if _, err := Parse(p, ".fb2"); err == nil {
		t.Fatal("accepted wrong cached extension")
	}
	for _, name := range []string{"page.html", "image.pdf", "empty.FB2"} {
		bad := tempBook(t, archiveData(t, map[string]string{name: "<p>not a book</p>"}))
		if _, _, err := ParseDownload(bad, ".download"); err == nil {
			t.Errorf("accepted unexpected file %q", name)
		}
	}
}
