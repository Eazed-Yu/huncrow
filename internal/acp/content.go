package acp

import (
	"bytes"
	"encoding/json"
	"mime"
	"net/url"
	"path"
	"path/filepath"
	"strings"
)

// ContentBlock is one piece of prompt or streamed content. Raw holds the
// original JSON for unrecognized block types.
type ContentBlock struct {
	Type        string          `json:"type"`
	Text        string          `json:"text,omitempty"`
	Data        string          `json:"data,omitempty"`
	MimeType    string          `json:"mimeType,omitempty"`
	URI         string          `json:"uri,omitempty"`
	Name        string          `json:"name,omitempty"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	Size        *int64          `json:"size,omitempty"`
	Resource    *TextResource   `json:"resource,omitempty"`
	Raw         json.RawMessage `json:"-"`
}

// TextResource is the value nested inside an embedded text resource block.
type TextResource struct {
	URI      string `json:"uri"`
	Text     string `json:"text"`
	MimeType string `json:"mimeType,omitempty"`
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mediaContent struct {
	Type     string `json:"type"`
	Data     string `json:"data"`
	MimeType string `json:"mimeType"`
	URI      string `json:"uri,omitempty"`
}

type linkedResource struct {
	Type        string `json:"type"`
	URI         string `json:"uri"`
	Name        string `json:"name"`
	MimeType    string `json:"mimeType,omitempty"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Size        *int64 `json:"size,omitempty"`
}

type embeddedResource struct {
	Type     string        `json:"type"`
	Resource *TextResource `json:"resource"`
}

// TextBlock creates a plain text content block.
func TextBlock(text string) ContentBlock {
	return ContentBlock{Type: "text", Text: text}
}

// ResourceLinkBlock creates a file link from an absolute path.
func ResourceLinkBlock(filePath string) ContentBlock {
	uri, name := fileURI(filePath)
	return ContentBlock{
		Type:     "resource_link",
		URI:      uri,
		Name:     name,
		MimeType: mime.TypeByExtension(path.Ext(name)),
	}
}

// EmbeddedTextBlock creates an embedded text resource for an absolute file path.
func EmbeddedTextBlock(filePath, text string) ContentBlock {
	uri, _ := fileURI(filePath)
	return ContentBlock{Type: "resource", Resource: &TextResource{URI: uri, Text: text, MimeType: "text/plain"}}
}

func fileURI(filePath string) (uri, name string) {
	filePath = filepath.ToSlash(filePath)
	u := url.URL{Scheme: "file", Path: filePath}
	switch {
	case isWindowsDrivePath(filePath):
		u.Path = "/" + strings.ReplaceAll(filePath, `\`, "/")
	case strings.HasPrefix(filePath, `\\`), strings.HasPrefix(filePath, "//"):
		slashed := strings.ReplaceAll(filePath, `\`, "/")
		u.Host, u.Path, _ = strings.Cut(slashed[2:], "/")
		u.Path = "/" + u.Path
	}
	return u.String(), path.Base(u.Path)
}

func isWindowsDrivePath(path string) bool {
	if len(path) < 3 || path[1] != ':' || (path[2] != '/' && path[2] != '\\') {
		return false
	}
	drive := path[0] | 0x20
	return 'a' <= drive && drive <= 'z'
}

// UnmarshalJSON accepts all block types and preserves unrecognized blocks.
func (b *ContentBlock) UnmarshalJSON(data []byte) error {
	kind, err := contentType(data)
	if err != nil {
		return err
	}
	block := ContentBlock{Type: kind}
	switch kind {
	case "text":
		var wire textContent
		err = json.Unmarshal(data, &wire)
		block.Text = wire.Text
	case "image", "audio":
		var wire mediaContent
		err = json.Unmarshal(data, &wire)
		block.Data, block.MimeType, block.URI = wire.Data, wire.MimeType, wire.URI
	case "resource_link":
		var wire linkedResource
		err = json.Unmarshal(data, &wire)
		block.URI, block.Name, block.MimeType = wire.URI, wire.Name, wire.MimeType
		block.Title, block.Description, block.Size = wire.Title, wire.Description, wire.Size
	case "resource":
		var wire embeddedResource
		err = json.Unmarshal(data, &wire)
		block.Resource = wire.Resource
	default:
		block.Raw = bytes.Clone(data)
	}
	if err == nil {
		*b = block
	}
	return err
}

// MarshalJSON writes required fields even if their string values are empty.
func (b ContentBlock) MarshalJSON() ([]byte, error) {
	if b.Raw != nil {
		return b.Raw, nil
	}
	switch b.Type {
	case "text":
		return json.Marshal(textContent{Type: b.Type, Text: b.Text})
	case "image", "audio":
		return json.Marshal(mediaContent{Type: b.Type, Data: b.Data, MimeType: b.MimeType, URI: b.URI})
	case "resource_link":
		return json.Marshal(linkedResource{
			Type: b.Type, URI: b.URI, Name: b.Name, MimeType: b.MimeType,
			Title: b.Title, Description: b.Description, Size: b.Size,
		})
	case "resource":
		return json.Marshal(embeddedResource{Type: b.Type, Resource: b.Resource})
	default:
		type fields ContentBlock
		return json.Marshal(fields(b))
	}
}

func contentType(data []byte) (string, error) {
	var header struct {
		Type string `json:"type"`
	}
	err := json.Unmarshal(data, &header)
	return header.Type, err
}
