package ebook

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"path"
	"sort"
	"strings"

	"golang.org/x/net/html"
)

func (b *Book) epub(a *archive) error {
	names, err := a.readingOrder()
	if err != nil {
		return err
	}
	for _, name := range names {
		data, err := a.read(name, maxExpanded)
		if err != nil {
			return err
		}
		if err := b.parseHTML(data); err != nil {
			return err
		}
	}
	return nil
}

func (a *archive) readingOrder() ([]string, error) {
	var names []string
	const container = "META-INF/container.xml"
	if a.files[container] == nil {
		// Some old exports contain only HTML files.
		for name := range a.files {
			switch strings.ToLower(path.Ext(name)) {
			case ".xhtml", ".html", ".htm":
				names = append(names, name)
			}
		}
		sort.Strings(names)
		return names, nil
	}
	raw, err := a.read(container, 1<<20)
	if err != nil {
		return nil, err
	}
	var c struct {
		Files []struct {
			Name string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(raw, &c); err != nil || len(c.Files) == 0 {
		return nil, errors.New("invalid EPUB container")
	}
	opf := path.Clean(c.Files[0].Name)
	raw, err = a.read(opf, 2<<20)
	if err != nil {
		return nil, err
	}
	var pkg struct {
		Items []struct {
			ID   string `xml:"id,attr"`
			Href string `xml:"href,attr"`
			Type string `xml:"media-type,attr"`
		} `xml:"manifest>item"`
		Spine []struct {
			Ref string `xml:"idref,attr"`
		} `xml:"spine>itemref"`
	}
	if err := xml.Unmarshal(raw, &pkg); err != nil {
		return nil, err
	}
	byID := make(map[string]string)
	for _, item := range pkg.Items {
		u, err := url.Parse(item.Href)
		if err != nil || u.Host != "" || u.IsAbs() {
			continue
		}
		if item.Type == "application/xhtml+xml" || item.Type == "text/html" || item.Type == "" {
			byID[item.ID] = path.Join(path.Dir(opf), u.Path)
		}
	}
	for _, item := range pkg.Spine {
		if name := byID[item.Ref]; name != "" {
			names = append(names, name)
		}
	}
	if len(names) > maxFiles {
		return nil, errors.New("EPUB spine too large")
	}
	return names, nil
}

func (b *Book) parseHTML(data []byte) error {
	z := html.NewTokenizer(bytes.NewReader(data))
	var title, text strings.Builder
	var skip string
	inTitle := false
	flush := func() error {
		err := b.add(title.String(), text.String())
		title.Reset()
		text.Reset()
		return err
	}
	for {
		kind := z.Next()
		switch kind {
		case html.ErrorToken:
			if z.Err() == io.EOF {
				return flush()
			}
			return z.Err()
		case html.TextToken:
			if skip != "" {
				continue
			}
			if inTitle {
				title.Write(z.Text())
			} else {
				text.Write(z.Text())
			}
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			tag, _ := z.TagName()
			name := string(tag)
			if skip != "" {
				if kind == html.EndTagToken && name == skip {
					skip = ""
				}
				continue
			}
			switch name {
			case "head", "style", "script", "nav", "noscript":
				if kind == html.StartTagToken {
					skip = name
				}
			case "h1", "h2", "h3":
				inTitle = kind == html.StartTagToken
				if inTitle {
					if strings.TrimSpace(text.String()) != "" {
						if err := flush(); err != nil {
							return err
						}
					} else if title.Len() > 0 {
						title.WriteByte(' ')
					}
				}
			case "p", "div", "li", "blockquote", "br":
				if kind != html.StartTagToken || name == "br" {
					text.WriteByte('\n')
				}
			}
		}
	}
}
