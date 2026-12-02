package acp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestResourceLinkFileURI(t *testing.T) {
	for _, tt := range []struct{ path, uri, name string }{
		{"/workspace/资料/hello #1.txt", "file:///workspace/%E8%B5%84%E6%96%99/hello%20%231.txt", "hello #1.txt"},
		{`C:\开发\my file.txt`, "file:///C:/%E5%BC%80%E5%8F%91/my%20file.txt", "my file.txt"},
		{"D:/开发/my file.txt", "file:///D:/%E5%BC%80%E5%8F%91/my%20file.txt", "my file.txt"},
		{`\\files\share\file ?.txt`, "file://files/share/file%20%3F.txt", "file ?.txt"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			link := ResourceLinkBlock(tt.path)
			if link.Type != "resource_link" || link.URI != tt.uri || link.Name != tt.name || link.MimeType == "" {
				t.Fatalf("ResourceLinkBlock(%q) = %+v", tt.path, link)
			}
			embedded := EmbeddedTextBlock(tt.path, "example")
			if embedded.Type != "resource" || embedded.Resource == nil || embedded.Resource.URI != tt.uri || embedded.Resource.Text != "example" {
				t.Fatalf("EmbeddedTextBlock(%q) = %+v", tt.path, embedded)
			}
		})
	}
}

func TestContentBlockJSON(t *testing.T) {
	for _, tt := range []struct {
		block ContentBlock
		wire  string
	}{
		{TextBlock(""), `{"type":"text","text":""}`},
		{ContentBlock{Type: "image", Data: "ZGF0YQ==", MimeType: "image/png"}, `{"type":"image","data":"ZGF0YQ==","mimeType":"image/png"}`},
		{ContentBlock{Type: "image"}, `{"type":"image","data":"","mimeType":""}`},
		{EmbeddedTextBlock("/workspace/file", ""), `{"type":"resource","resource":{"uri":"file:///workspace/file","text":"","mimeType":"text/plain"}}`},
		{ContentBlock{Type: "resource_link", URI: "file:///file", Name: "file", Title: "File", Size: new(int64)}, `{"type":"resource_link","uri":"file:///file","name":"file","title":"File","size":0}`},
		{ContentBlock{Type: "future_content", Raw: json.RawMessage(futureContent)}, futureContent},
	} {
		t.Run(tt.block.Type, func(t *testing.T) {
			var want map[string]any
			if err := json.Unmarshal([]byte(tt.wire), &want); err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(tt.block)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(encoded, &got); err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("marshal = %s, %v, want %s", encoded, err, tt.wire)
			}
			var decoded ContentBlock
			if err := json.Unmarshal([]byte(tt.wire), &decoded); err != nil || !reflect.DeepEqual(decoded, tt.block) {
				t.Fatalf("unmarshal = %+v, %v, want %+v", decoded, err, tt.block)
			}
		})
	}
}
