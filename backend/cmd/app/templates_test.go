package main

import (
	"bytes"
	"encoding/json"
	"html/template"
	"strings"
	"testing"
	"time"
)

func TestTemplates(t *testing.T) {
	const root = "../../../frontentd/templates/"
	tpl, err := template.ParseGlob(root + "*.html")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.ParseGlob(root + "partials/*.html"); err != nil {
		t.Fatal(err)
	}
	const title = `Тест "главы" & <слово>`
	const content = "Строка 1\nСтрока </script> 2"
	type data = map[string]any
	book := data{"Title": title, "ID": 42, "Favorite": true, "Author": data{"String": "Автор"}, "FlibustaID": data{"String": "42"}, "ProgressPercent": data{"Int32": 50}}
	type chapter struct {
		Index   int    `json:"index"`
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	chapters := []chapter{{1, title, content}}
	for name, value := range map[string]any{
		"index.html": nil, "login.html": nil, "register.html": nil, "401.html": nil,
		"verify.html":    data{"token": "abc"},
		"profile.html":   data{"User": data{"Username": "Имя", "CreatedAt": data{"Time": time.Now()}}},
		"library.html":   data{"Books": []data{book}},
		"book_card.html": data{"books": []data{book}},
		"library_button": book,
		"reader.html":    data{"bookID": 42, "chapter": 1, "book": book, "structure": data{"Chapters": chapters}},
	} {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			if err := tpl.ExecuteTemplate(&out, name, value); err != nil {
				t.Fatal(err)
			}
			got := out.String()
			if strings.Contains(got, "ZgotmplZ") || strings.Contains(got, "<слово>") {
				t.Fatal("incorrect output encoding")
			}
			if name == "book_card.html" && !strings.Contains(got, "toggle?favorite=false") {
				t.Error("favorite not rendered")
			}
			if name != "reader.html" {
				return
			}
			_, raw, ok := strings.Cut(got, `id="chapters">`)
			if !ok {
				t.Fatal("no chapter JSON")
			}
			raw, _, _ = strings.Cut(raw, "</script>")
			var result []chapter
			if err := json.Unmarshal([]byte(raw), &result); err != nil {
				t.Fatal(err)
			}
			if len(result) != 1 || result[0] != chapters[0] {
				t.Errorf("chapter text changed: %+v", result)
			}
		})
	}
}

func TestNativeForms(t *testing.T) {
	const root = "../../../frontentd/templates/"
	tpl, err := template.ParseGlob(root + "*.html")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tpl.ParseGlob(root + "partials/*.html"); err != nil {
		t.Fatal(err)
	}
	type data = map[string]any
	book := data{"ID": 42, "FlibustaID": data{"String": "900"}, "AccountID": 8, "Query": "Мир & книги", "Title": "Книга", "Favorite": false}
	for _, tc := range []struct {
		page      string
		context   data
		fragments []string
	}{
		{"index.html", data{"searched": true, "books": []data{book}, "AccountID": 8}, []string{`method="get" action="/"`, `action="/api/library/42/toggle?favorite=true"`, `name="account" value="8"`, `value="Мир &amp; книги"`}},
		{"register.html", data{"sent": true}, []string{"Регистрация успешна!"}},
		{"login.html", data{"error": "Ошибка входа"}, []string{`class="error show"`, "Ошибка входа"}},
		{"library.html", data{"Books": []data{book}, "AccountID": 8}, []string{`src="/cover/900"`, `hx-swap="delete"`, `action="/api/library/42/toggle?favorite=false"`, `name="account" value="8"`}},
		{"library.html", data{"Books": []data{book, book}, "Page": 2, "Prev": 1, "Next": 3}, []string{`href="/library?page=1"`, `href="/library?page=3"`, `name="page" value="2"`}},
		{"library.html", data{"Books": []data{book}, "Page": 3, "Prev": 2}, []string{`name="page" value="2"`}},
		{"library.html", data{"Page": 4, "Prev": 3}, []string{"На этой странице больше нет книг"}},
	} {
		var out bytes.Buffer
		if err := tpl.ExecuteTemplate(&out, tc.page, tc.context); err != nil {
			t.Fatal(err)
		}
		for _, frag := range tc.fragments {
			if !strings.Contains(out.String(), frag) {
				t.Errorf("%s missing %s", tc.page, frag)
			}
		}
		if tc.page == "register.html" && strings.Contains(out.String(), `id="register-form"`) {
			t.Error("registration form still present after email sent")
		}
	}
}
