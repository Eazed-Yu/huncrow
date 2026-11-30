package markdown

import (
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// IsMarkdownPath reports whether the path has a recognized Markdown extension.
func IsMarkdownPath(name string) bool {
	switch strings.ToLower(path.Ext(strings.ReplaceAll(name, `\`, "/"))) {
	case ".md", ".markdown", ".mdown", ".mkd", ".mdx":
		return true
	default:
		return false
	}
}

// AssetKind identifies how a Markdown link or image target should be handled.
type AssetKind uint8

const (
	AssetLocal AssetKind = iota
	AssetRemote
	AssetAnchor
)

var assetScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// ResolveAsset classifies a Markdown target and resolves local paths lexically
// against the document directory. It preserves a remote target when URL parsing
// fails and a local path when percent decoding fails.
func ResolveAsset(docPath, src string) (AssetKind, string) {
	target := trimAssetTarget(src)
	if anchor, ok := strings.CutPrefix(target, "#"); ok {
		return AssetAnchor, anchor
	}
	if !assetDrivePath(target) && assetScheme.MatchString(target) {
		return AssetRemote, normalizeRemoteAsset(target)
	}
	if end := strings.IndexAny(target, "?#"); end >= 0 {
		target = target[:end]
	}
	if target == "" {
		return AssetLocal, ""
	}
	if decoded, err := url.PathUnescape(target); err == nil {
		target = decoded
	}
	return AssetLocal, resolveLocalAsset(docPath, target)
}

func normalizeRemoteAsset(target string) string {
	parsed, err := url.Parse(target)
	if err != nil {
		return target
	}
	normalized := parsed.String()
	if _, fragment, ok := strings.Cut(target, "#"); ok && fragment == "" {
		return normalized + "#"
	}
	return normalized
}

func trimAssetTarget(src string) string {
	target := strings.TrimSpace(src)
	if offset := assetTitleOffset(target); offset > 0 {
		prefix := strings.TrimRightFunc(target[:offset], unicode.IsSpace)
		if len(prefix) < offset {
			target = prefix
		}
	}
	if strings.HasPrefix(target, "<") {
		if dest, width := inlineLinkDelimited(target); width == len(target) {
			return dest
		}
	}
	return target
}

// A trailing title starts at the last unescaped matching delimiter. The title
// scanner verifies that it closes exactly at the end of the target.
func assetTitleOffset(target string) int {
	if len(target) < 3 {
		return 0
	}
	open := target[len(target)-1]
	switch open {
	case '"', '\'':
	case ')':
		open = '('
	default:
		return 0
	}
	for end := len(target) - 1; end > 0; {
		pos := strings.LastIndexByte(target[:end], open)
		if pos < 0 {
			break
		}
		end = pos
		for end > 0 && target[end-1] == '\\' {
			end--
		}
		if (pos-end)%2 != 0 {
			continue
		}
		if _, width := inlineLinkDelimited(target[pos:]); width == len(target)-pos {
			return pos
		}
		break
	}
	return 0
}

func assetDrivePath(name string) bool {
	return len(name) >= 2 && name[1] == ':' && ('A' <= name[0] && name[0] <= 'Z' || 'a' <= name[0] && name[0] <= 'z')
}

// Explicit roots fix the path dialect. Relative names inherit the document's
// dialect when known. Ambiguous relative names use the host's path rules.
func resolveLocalAsset(docPath, target string) string {
	switch {
	case assetWindowsRoot(target):
		return resolveWindowsAsset(docPath, target)
	case path.IsAbs(target):
		return path.Clean(target)
	case assetWindowsRoot(docPath):
		return resolveWindowsAsset(docPath, target)
	case path.IsAbs(docPath):
		return path.Join(path.Dir(docPath), strings.ReplaceAll(target, `\`, "/"))
	case strings.ContainsRune(docPath, '\\') || strings.ContainsRune(target, '\\'):
		return resolveWindowsAsset(docPath, target)
	default:
		return filepath.Join(filepath.Dir(docPath), target)
	}
}

func assetWindowsRoot(name string) bool {
	if assetDrivePath(name) || strings.HasPrefix(name, `\`) {
		return true
	}
	if strings.HasPrefix(name, "//") {
		volume, _ := splitAssetVolume(strings.ReplaceAll(name, `\`, "/"))
		return volume != ""
	}
	return false
}

func resolveWindowsAsset(docPath, target string) string {
	docVolume, docTail := splitAssetVolume(strings.ReplaceAll(docPath, `\`, "/"))
	if docTail == "" && strings.HasPrefix(docVolume, "//") {
		docTail = "/"
	}
	volume, tail := splitAssetVolume(strings.ReplaceAll(target, `\`, "/"))
	switch {
	case strings.HasPrefix(volume, "//") && tail == "":
		return strings.ReplaceAll(volume, "/", `\`)
	case path.IsAbs(tail):
		if volume == "" {
			volume = docVolume
		}
	case volume == "" || strings.EqualFold(volume, docVolume):
		tail = path.Join(path.Dir(docTail), tail)
		if volume == "" {
			volume = docVolume
		}
	}
	return strings.ReplaceAll(volume+path.Clean(tail), "/", `\`)
}

// Keep the UNC host and share outside path.Clean, so .. cannot escape a share.
func splitAssetVolume(name string) (string, string) {
	if assetDrivePath(name) {
		return name[:2], name[2:]
	}
	if unc, ok := strings.CutPrefix(name, "//"); ok {
		host, remainder, _ := strings.Cut(unc, "/")
		share, _, _ := strings.Cut(remainder, "/")
		if host != "" && host != "." && host != ".." && share != "" && share != "." && share != ".." {
			end := len("//") + len(host) + len("/") + len(share)
			return name[:end], name[end:]
		}
	}
	return "", name
}
