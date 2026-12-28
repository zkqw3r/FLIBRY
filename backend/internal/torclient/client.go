package torclient

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// SOCKS5 resolves catalog names at the proxy, including .onion addresses.
func NewTorClient(proxyURL string) (*http.Client, error) {
	proxy, err := url.Parse(proxyURL)
	if err != nil || (proxy.Scheme != "socks5" && proxy.Scheme != "socks5h") || proxy.Hostname() == "" || proxy.Port() == "" {
		return nil, errors.New("invalid SOCKS5 proxy URL")
	}
	transport := &http.Transport{
		Proxy:               http.ProxyURL(proxy),
		MaxConnsPerHost:     12,
		IdleConnTimeout:     60 * time.Second,
		TLSHandshakeTimeout: 15 * time.Second,
	}
	return &http.Client{
		Transport: retryTransport{base: transport, delay: 750 * time.Millisecond},
		Timeout:   180 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || !SameOrigin(via[0].URL, req.URL) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}, nil
}

func SameOrigin(base, target *url.URL) bool {
	return (base.Scheme == "http" || base.Scheme == "https") && base.Hostname() != "" &&
		base.Scheme == target.Scheme && strings.EqualFold(base.Host, target.Host) &&
		base.User == nil && target.User == nil && target.Opaque == ""
}
