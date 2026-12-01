package colortheme

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const (
	vscodeThemesHost = "vscodethemes.com"
	marketplaceHost  = "marketplace.visualstudio.com"
	openVSXHost      = "open-vsx.org"
)

// SourceRef describes one remote theme source. Confine mutation of a shared
// SourceRef to one goroutine.
type SourceRef struct {
	Kind      string // "vscodethemes", "marketplace", "openvsx", "extension", or "direct"
	Publisher string
	Extension string
	ThemeSlug string // optional theme slug on vscodethemes.com
	DirectURL string // set for a direct JSON or VSIX download
}

var (
	extensionSegment = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]*$`)
	themeSlugSegment = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N}_. -]*$`)
)

// ParseSource accepts a publisher.extension identifier, a supported registry
// page, or an HTTP(S) URL whose path ends in .json or .vsix.
func ParseSource(input string) (SourceRef, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return SourceRef{}, fmt.Errorf("theme source is empty")
	}
	if host, _, ok := strings.Cut(input, "/"); ok && registrySourceKind(host) != "" {
		input = "https://" + input
	}
	if !strings.Contains(input, ":") && !strings.ContainsAny(input, "/\\?#") {
		return extensionSource("extension", input)
	}
	u, err := parseHTTPURL(input)
	if err != nil {
		return SourceRef{}, fmt.Errorf("invalid theme source: %w", err)
	}
	var registryErr error
	if kind := registrySourceKind(u.Host); kind != "" {
		source, err := registrySource(kind, u)
		if err == nil {
			return source, nil
		}
		registryErr = err
	}
	switch strings.ToLower(path.Ext(u.Path)) {
	case ".json", ".vsix":
		return SourceRef{Kind: "direct", DirectURL: input}, nil
	}
	if registryErr != nil {
		return SourceRef{}, registryErr
	}
	return SourceRef{}, fmt.Errorf("unsupported theme URL; expected a registry page or a direct .json or .vsix file")
}

func registrySourceKind(host string) string {
	switch strings.ToLower(host) {
	case vscodeThemesHost:
		return "vscodethemes"
	case marketplaceHost:
		return "marketplace"
	case openVSXHost:
		return "openvsx"
	default:
		return ""
	}
}

func registrySource(kind string, u *url.URL) (SourceRef, error) {
	if strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
		return SourceRef{}, fmt.Errorf("invalid %s theme URL path", kind)
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/"), "/")
	switch kind {
	case "vscodethemes":
		if (len(parts) == 2 || len(parts) == 3) && parts[0] == "e" {
			source, err := extensionSource(kind, parts[1])
			if err != nil || len(parts) == 2 {
				return source, err
			}
			if themeSlugSegment.MatchString(parts[2]) {
				source.ThemeSlug = parts[2]
				return source, nil
			}
		}
	case "marketplace":
		query, err := url.ParseQuery(u.RawQuery)
		if len(parts) == 1 && parts[0] == "items" && err == nil && len(query["itemName"]) == 1 {
			return extensionSource(kind, query.Get("itemName"))
		}
	case "openvsx":
		if len(parts) == 3 && parts[0] == "extension" {
			return extensionSource(kind, parts[1]+"."+parts[2])
		}
	}
	return SourceRef{}, fmt.Errorf("invalid %s theme URL", kind)
}

func extensionSource(kind, id string) (SourceRef, error) {
	publisher, extension, found := strings.Cut(id, ".")
	if !found || !extensionSegment.MatchString(publisher) || !extensionSegment.MatchString(extension) {
		return SourceRef{}, fmt.Errorf("invalid theme extension ID %q; expected publisher.extension", id)
	}
	return SourceRef{Kind: kind, Publisher: publisher, Extension: extension}, nil
}

func parseHTTPURL(input string) (*url.URL, error) {
	u, err := url.Parse(input)
	if err != nil {
		return nil, err
	}
	if err := validateHTTPURL(u); err != nil {
		return nil, err
	}
	return u, nil
}

func validateHTTPURL(u *url.URL) error {
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return fmt.Errorf("expected an HTTP(S) URL with a host and without credentials")
	}
	if strings.Contains(u.Path, "\\") || strings.Contains(u.Hostname(), "%") || strings.IndexFunc(u.Path, unicode.IsControl) >= 0 {
		return fmt.Errorf("invalid HTTP(S) URL path or host")
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return fmt.Errorf("invalid HTTP(S) URL port")
		}
	}
	return nil
}
