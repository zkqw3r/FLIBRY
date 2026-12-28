package torclient

import (
	"net/http"
	"testing"
)

func TestProxyAndRedirects(t *testing.T) {
	if _, err := NewTorClient("http://proxy.example:123"); err == nil {
		t.Fatal("expected invalid scheme")
	}
	c, err := NewTorClient("socks5h://tor:9050")
	if err != nil {
		t.Fatal(err)
	}
	first, _ := http.NewRequest("GET", "https://books.example/start", nil)
	for target, want := range map[string]bool{"https://books.example/next": true, "https://other.example/": false, "http://books.example/": false} {
		req, _ := http.NewRequest("GET", target, nil)
		if ok := c.CheckRedirect(req, []*http.Request{first}) == nil; ok != want {
			t.Error(target)
		}
	}
}
