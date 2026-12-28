package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPageNegotiation(t *testing.T) {
	r := httptest.NewRequest("POST", "/login", nil)
	if wantsPage(r) {
		t.Fatal("API response should stay JSON")
	}
	r.Header.Set("Accept", "text/html,application/xhtml+xml")
	if !wantsPage(r) {
		t.Fatal("browser form expected a page")
	}
	r.Header.Set("HX-Request", "true")
	if wantsPage(r) {
		t.Fatal("expected HTMX response")
	}
}

func TestOldTabAfterAccountSwitch(t *testing.T) {
	for _, test := range []struct {
		header, form string
		stale        bool
	}{
		{"", "", false}, {"42", "42", false}, {"27", "", true}, {"", "27", true}, {"42", "27", true},
	} {
		r := httptest.NewRequest("POST", "/api/library/10/toggle", strings.NewReader("q=book&account="+test.form))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		r.Header.Set("X-Flibry-Account", test.header)
		if staleAccount(r, 42) != test.stale {
			t.Errorf("case %+v", test)
		}
		if r.PostFormValue("q") != "book" {
			t.Error("form data lost")
		}
	}
}

func TestLibraryPage(t *testing.T) {
	for raw, want := range map[string]int{
		"1": 1, "2": 2, "89478486": 89478486, "89478487": 0,
		"0": 0, "-1": 0, "": 0, "2.5": 0, "4294967297": 0,
	} {
		got, ok := libraryPage(raw)
		if got != want || ok != (want > 0) {
			t.Errorf("page %q gave %d, %t", raw, got, ok)
		}
	}
}
