package gitx

import (
	"net/url"
	"path"
	"strconv"
	"strings"
)

// FileURL links to a repository-relative path at ref. Lines are a zero-based
// half-open range. It returns an empty string when the link cannot be built.
func (h Hosting) FileURL(ref, path string, start, end int) string {
	base := h.webBase()
	if base == "" || !validHostingRef(ref) || !validHostingPath(path) {
		return ""
	}
	if h.Kind == HostAzure {
		return azureFileURL(base, ref, path, start, end)
	}

	route, refPath := "/blob/", escapeHostingPath(ref)
	switch h.Kind {
	case HostGitHub, HostGitee:
	case HostGitLab:
		route = "/-/blob/"
	case HostBitbucket:
		route, refPath = "/src/", url.PathEscape(ref)
	case HostGitea:
		typ, name := hostingRefType(ref)
		route, refPath = "/src/"+typ+"/", escapeHostingPath(name)
	default:
		return ""
	}
	link := base + route + refPath + "/" + escapeHostingPath(path)
	if fragment := h.lineFragment(start, end); fragment != "" {
		link += h.sourceViewQuery(path) + fragment
	}
	return link
}

func (h Hosting) sourceViewQuery(file string) string {
	// GitHub and Gitea need the source view to resolve Markdown line anchors.
	switch strings.ToLower(path.Ext(file)) {
	case ".md", ".livemd", ".markdown", ".mdown", ".mdwn", ".mkd", ".mkdn", ".mkdown", ".ronn", ".scd", ".workbook":
		switch h.Kind {
		case HostGitHub:
			return "?plain=1"
		case HostGitea:
			return "?display=source"
		}
	}
	return ""
}

func (h Hosting) lineFragment(start, end int) string {
	if start < 0 || end <= start {
		return ""
	}
	prefix, separator := "#L", "-L"
	switch h.Kind {
	case HostGitLab, HostGitee:
		separator = "-"
	case HostBitbucket:
		prefix, separator = "#lines-", ":"
	}
	line := prefix + strconv.Itoa(start+1)
	if end > start+1 {
		line += separator + strconv.Itoa(end)
	}
	return line
}

func azureFileURL(base, ref, path string, start, end int) string {
	typ, name := hostingRefType(ref)
	version := "GB" + name
	switch typ {
	case "commit":
		version = "GC" + name
	case "tag":
		version = "GT" + name
	}
	query := url.Values{"path": {"/" + path}, "version": {version}}
	if start >= 0 && end > start {
		query.Set("line", strconv.Itoa(start+1))
		if end > start+1 {
			query.Set("lineEnd", strconv.Itoa(end))
		}
	}
	return base + "?" + query.Encode()
}

// CommitURL links to a commit. It returns an empty string when the link cannot
// be built.
func (h Hosting) CommitURL(hash string) string {
	base := h.webBase()
	if base == "" || !hostingHex(hash) {
		return ""
	}
	switch h.Kind {
	case HostGitHub, HostGitee, HostAzure, HostGitea:
		return base + "/commit/" + hash
	case HostGitLab:
		return base + "/-/commit/" + hash
	case HostBitbucket:
		return base + "/commits/" + hash
	default:
		return ""
	}
}

// CompareURL opens the comparison for merging head into base. It returns an
// empty string when the link cannot be built.
func (h Hosting) CompareURL(base, head string) string {
	repo := h.webBase()
	base, head = strings.TrimPrefix(base, localBranchPrefix), strings.TrimPrefix(head, localBranchPrefix)
	if repo == "" || !validHostingRef(base) || !validHostingRef(head) {
		return ""
	}
	if h.Kind == HostAzure {
		query := url.Values{"sourceRef": {head}, "targetRef": {base}}
		return repo + "/pullrequestcreate?" + query.Encode()
	}
	comparison := escapeHostingPath(base) + "..." + escapeHostingPath(head)
	switch h.Kind {
	case HostGitHub:
		return repo + "/compare/" + comparison + "?expand=1"
	case HostGitLab:
		return repo + "/-/compare/" + comparison
	case HostBitbucket:
		return repo + "/branches/compare/" + url.PathEscape(head) + "%0D" + url.PathEscape(base)
	case HostGitee, HostGitea:
		return repo + "/compare/" + comparison
	default:
		return ""
	}
}

func (h Hosting) webBase() string {
	u, err := url.Parse(h.Base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !validHostingHost(u) ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || encodedHostingSlash(u) {
		return ""
	}
	if !validHostingPath(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/")) {
		return ""
	}
	return strings.TrimSuffix(u.String(), "/")
}

func validHostingRef(ref string) bool {
	return validHostingPath(ref) && !strings.Contains(ref, "..") && !strings.ContainsRune(ref, ':')
}

func hostingRefType(ref string) (typ, name string) {
	if name, ok := strings.CutPrefix(ref, localBranchPrefix); ok {
		return "branch", name
	}
	if name, ok := strings.CutPrefix(ref, tagPrefix); ok {
		return "tag", name
	}
	if (len(ref) == 40 || len(ref) == 64) && hostingHex(ref) {
		return "commit", ref
	}
	return "branch", ref
}

func hostingHex(value string) bool {
	return value != "" && !strings.ContainsFunc(value, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F')
	})
}
