package torclient

import (
	"errors"
	"io"
	"net/http"
	"syscall"
	"time"
)

// An onion connection can close before the first HTTP response byte. Only
// repeat bodyless reads, within the original request's deadline. A response
// body (including a partially read book) always belongs to the caller.
type retryTransport struct {
	base  http.RoundTripper
	delay time.Duration
}

func (tr retryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || (req.Body != nil && req.Body != http.NoBody) {
		return tr.base.RoundTrip(req)
	}
	for attempt := 0; ; attempt++ {
		if err := req.Context().Err(); err != nil {
			return nil, err
		}
		resp, err := tr.base.RoundTrip(req.Clone(req.Context()))
		if resp != nil || err == nil || attempt >= 3 || !earlyClose(err) {
			return resp, err
		}
		select {
		case <-req.Context().Done():
			return nil, req.Context().Err()
		case <-time.After(tr.delay << attempt):
		}
	}
}

func earlyClose(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

func (tr retryTransport) CloseIdleConnections() {
	if c, ok := tr.base.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}
