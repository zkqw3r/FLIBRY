package flibusta

import (
	"context"
	"errors"
	"io"
	"net/http"
)

const maxCoverSize = 5 << 20

func CoverType(data []byte) string {
	if len(data) > maxCoverSize {
		return ""
	}
	switch mime := http.DetectContentType(data); mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return mime
	}
	return ""
}

func FetchCover(ctx context.Context, client *http.Client, base, href string) ([]byte, error) {
	u := CatalogURL(base, href)
	if u == "" {
		return nil, errors.New("invalid cover URL")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxCoverSize {
		return nil, errors.New("cover unavailable")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxCoverSize+1))
	if err != nil || CoverType(data) == "" {
		return nil, errors.New("invalid cover")
	}
	return data, nil
}
