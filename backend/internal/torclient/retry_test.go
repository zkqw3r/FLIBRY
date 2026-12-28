package torclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"syscall"
	"testing"
	"time"
)

type trip func(*http.Request) (*http.Response, error)

func (fn trip) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestRetryEarlyClose(t *testing.T) {
	for _, initial := range []error{io.EOF, io.ErrUnexpectedEOF, syscall.ECONNRESET, syscall.EPIPE} {
		calls := 0
		rt := retryTransport{base: trip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls == 1 {
				return nil, fmt.Errorf("transfer: %w", initial)
			}
			return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
		})}
		req, _ := http.NewRequest("GET", "http://books.example/opds/search", nil)
		resp, err := rt.RoundTrip(req)
		if err != nil || resp.StatusCode != 200 || calls != 2 {
			t.Fatalf("initial=%v calls=%d err=%v", initial, calls, err)
		}
	}
}

func TestRetryBounds(t *testing.T) {
	for _, tc := range []struct {
		method string
		body   io.Reader
		err    error
		want   int
	}{
		{"GET", nil, io.EOF, 4},
		{"GET", nil, context.DeadlineExceeded, 1},
		{"GET", nil, errors.New("other error"), 1},
		{"POST", nil, io.EOF, 1},
		{"GET", strings.NewReader("some data"), io.EOF, 1},
		{"GET", nil, nil, 1},
	} {
		calls := 0
		rt := retryTransport{base: trip(func(r *http.Request) (*http.Response, error) {
			calls++
			if tc.err == nil {
				return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
			}
			return nil, tc.err
		})}
		req, _ := http.NewRequest(tc.method, "http://books.example", tc.body)
		resp, err := rt.RoundTrip(req)
		if calls != tc.want || !errors.Is(err, tc.err) || (err == nil && resp.StatusCode != 503) {
			t.Fatalf("%s %v gave %d attempts, err=%v", tc.method, tc.err, calls, err)
		}
	}
}

func TestRetryCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	rt := retryTransport{delay: time.Hour, base: trip(func(r *http.Request) (*http.Response, error) {
		calls++
		cancel()
		return nil, io.EOF
	})}
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://books.example", nil)
	if _, err := rt.RoundTrip(req); !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatal("cancellation did not stop retries")
	}
}
