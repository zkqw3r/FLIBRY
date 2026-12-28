package flibusta

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/zkqw3r/FLIBRY/internal/torclient"
)

var validID = regexp.MustCompile(`^[a-zA-Z0-9-]{1,99}$`)

func ValidID(id string) bool { return validID.MatchString(id) }

// CatalogURL is also used for records written by older versions of the app.
func CatalogURL(base, href string) string {
	u, err := url.Parse(base)
	if err != nil || href == "" || strings.Contains(href, `\`) {
		return ""
	}
	target, err := u.Parse(href)
	if err != nil || !torclient.SameOrigin(u, target) {
		return ""
	}
	target.Fragment = ""
	return target.String()
}

// Some feeds publish a numeric Atom book ID or a metadata link instead
// of a direct FB2/EPUB link. Use only its number to construct our own
// download URL on the configured catalog. Never follow a feed's mirror.
var (
	atomBookID = regexp.MustCompile(`(?i)^(?:[a-z0-9.,_-]+:)*(?:book|b):([1-9][0-9]{0,18})$`)
	bookPath   = regexp.MustCompile(`^/(?:opds/)?b/([1-9][0-9]{0,18})(?:/(?:fb2(?:\.zip)?|epub|download))?/?$`)
)

func (e OPDSEntry) BookID(base string) string {
	var original, metadata string
	for _, link := range e.Links {
		u, err := url.Parse(CatalogURL(base, link.Href))
		if err != nil || u.Path == "" {
			continue
		}
		parts := strings.Split(strings.Trim(u.EscapedPath(), "/"), "/")
		if len(parts) == 3 && parts[0] == "b" && ValidID(parts[1]) &&
			(parts[2] == "epub" || parts[2] == "fb2" || parts[2] == "fb2.zip") {
			return parts[1]
		}
		if match := bookPath.FindStringSubmatch(u.EscapedPath()); match != nil {
			if parts[len(parts)-1] == "download" {
				original = match[1]
			} else if metadata == "" {
				metadata = match[1]
			}
		}
	}
	if original != "" {
		return original
	}
	id := strings.TrimSpace(e.ID)
	if match := atomBookID.FindStringSubmatch(id); match != nil {
		return match[1]
	}
	if u, err := url.Parse(CatalogURL(base, id)); err == nil {
		if match := bookPath.FindStringSubmatch(u.EscapedPath()); match != nil {
			return match[1]
		}
	}
	return metadata
}

// A generic download link can point to a scanned book. Skip only known
// incompatible formats when no other acquisition option is advertised.
func (e OPDSEntry) UnsupportedOnly(base string) bool {
	unsupported := false
	for _, link := range e.Links {
		u, err := url.Parse(CatalogURL(base, link.Href))
		if err != nil || u.Path == "" {
			continue
		}
		path := strings.TrimSuffix(u.EscapedPath(), "/")
		if strings.HasSuffix(path, "/fb2") || strings.HasSuffix(path, "/fb2.zip") || strings.HasSuffix(path, "/epub") {
			return false
		}
		if !strings.HasSuffix(path, "/download") && !strings.Contains(link.Rel, "/acquisition") {
			continue
		}
		media, _, _ := strings.Cut(link.Type, ";")
		switch strings.ToLower(strings.TrimSpace(media)) {
		case "application/pdf", "image/vnd.djvu", "image/x-djvu", "application/x-djvu", "application/djvu":
			unsupported = true
		default:
			return false
		}
	}
	return unsupported
}

func (e OPDSEntry) CoverURL(base string) string {
	var thumbnail string
	for _, link := range e.Links {
		switch link.Rel {
		case "http://opds-spec.org/image", "http://opds-spec.org/cover":
			if u := CatalogURL(base, link.Href); u != "" {
				return u
			}
		case "http://opds-spec.org/image/thumbnail", "http://opds-spec.org/thumbnail":
			thumbnail = CatalogURL(base, link.Href)
		}
	}
	return thumbnail
}
