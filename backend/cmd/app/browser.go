package main

import (
	"net/http"
	"strconv"
	"strings"
)

// A regular browser form expects a page or a redirect. Keep existing JSON and
// fragment responses for HTMX and for API clients without an HTML Accept header.
func wantsPage(r *http.Request) bool {
	return r.Header.Get("HX-Request") != "true" && strings.Contains(r.Header.Get("Accept"), "text/html")
}

// Page IDs only detect a stale tab. Authorization always uses the session.
func staleAccount(r *http.Request, userID int32) bool {
	if userID <= 0 {
		return false
	}
	want := strconv.FormatInt(int64(userID), 10)
	if id := r.Header.Get("X-Flibry-Account"); id != "" && id != want {
		return true
	}
	if r.Method == http.MethodPost && strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded") {
		if id := r.PostFormValue("account"); id != "" && id != want {
			return true
		}
	}
	return false
}

const libraryPageSize = 24

func libraryPage(raw string) (int, bool) {
	const maxPage = (1<<31-1)/libraryPageSize + 1
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n == 0 || n > maxPage {
		return 0, false
	}
	return int(n), true
}
