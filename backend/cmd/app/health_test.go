package main

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadiness(t *testing.T) {
	for _, test := range []struct {
		err    error
		status int
	}{
		{nil, 200}, {errors.New("private database detail"), 503},
	} {
		rec := httptest.NewRecorder()
		readiness(func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("missing deadline")
			}
			return test.err
		})(rec, httptest.NewRequest("GET", "/healthz", nil))
		if rec.Code != test.status || strings.Contains(rec.Body.String(), "private") {
			t.Fatalf("unexpected status or response: %d %q", rec.Code, rec.Body.String())
		}
	}
}
