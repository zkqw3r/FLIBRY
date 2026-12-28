package ebook

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"golang.org/x/net/html/charset"
)

func (a *archive) fb2Name() string {
	var first string
	for name := range a.files {
		if strings.HasSuffix(strings.ToLower(name), ".fb2") && (first == "" || name < first) {
			first = name
		}
	}
	return first
}

// Flush at section boundaries so nested sections keep their original order.
// Only body text belongs in the reader, never metadata or binary attachments.
func (b *Book) parseFB2(r io.Reader) error {
	dec := xml.NewDecoder(r)
	dec.CharsetReader = charset.NewReaderLabel
	var title, text strings.Builder
	var inBody, inTitle, root bool
	flush := func() error {
		err := b.add(title.String(), text.String())
		title.Reset()
		text.Reset()
		return err
	}
	depth := 0
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return flush()
		}
		if err != nil {
			return err
		}
		switch v := tok.(type) {
		case xml.StartElement:
			depth++
			if depth > 256 {
				return errors.New("FB2 nesting too deep")
			}
			if depth == 1 {
				if root || v.Name.Local != "FictionBook" {
					return errors.New("invalid FB2 root")
				}
				root = true
			}
			if depth == 2 && v.Name.Local == "body" {
				inBody = true
			}
			if !inBody {
				continue
			}
			switch v.Name.Local {
			case "section":
				if err := flush(); err != nil {
					return err
				}
			case "title":
				inTitle = true
			case "empty-line":
				text.WriteByte('\n')
			}
		case xml.CharData:
			if !inBody {
				continue
			}
			if inTitle {
				title.Write(v)
			} else {
				text.Write(v)
			}
		case xml.EndElement:
			depth--
			if !inBody {
				continue
			}
			switch v.Name.Local {
			case "title":
				inTitle = false
			case "p", "v", "subtitle":
				if inTitle {
					title.WriteByte(' ')
				} else {
					text.WriteByte('\n')
				}
			case "section", "body":
				if err := flush(); err != nil {
					return err
				}
				if v.Name.Local == "body" {
					inBody = false
				}
			}
		}
	}
}
