package gitx

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestParseHosting(t *testing.T) {
	for _, test := range []struct {
		name, remote string
		hint         HostKind
		want         Hosting
	}{
		{"github https", "https://GitHub.com/owner/repo.git", HostGitLab, Hosting{HostGitHub, "https://github.com/owner/repo"}},
		{"credentials", "https://user:secret@github.com/owner/repo.git?token=secret#fragment", HostUnknown, Hosting{HostGitHub, "https://github.com/owner/repo"}},
		{"github ssh", "ssh://git@github.com:22/owner/repo.git", HostUnknown, Hosting{HostGitHub, "https://github.com/owner/repo"}},
		{"github alternate ssh", "ssh://git@ssh.github.com:443/owner/repo.git", HostUnknown, Hosting{HostGitHub, "https://github.com/owner/repo"}},
		{"gitlab subgroup", "git@gitlab.com:group/sub/repo.git", HostUnknown, Hosting{HostGitLab, "https://gitlab.com/group/sub/repo"}},
		{"bitbucket", "https://bitbucket.org/workspace/repo", HostUnknown, Hosting{HostBitbucket, "https://bitbucket.org/workspace/repo"}},
		{"gitee", "gitee.com:owner/repo.git", HostUnknown, Hosting{HostGitee, "https://gitee.com/owner/repo"}},
		{"azure web", "https://org@dev.azure.com/org/Project%20One/_git/repo/", HostUnknown, Hosting{HostAzure, "https://dev.azure.com/org/Project%20One/_git/repo"}},
		{"azure scp", "git@ssh.dev.azure.com:v3/org/project/repo", HostUnknown, Hosting{HostAzure, "https://dev.azure.com/org/project/_git/repo"}},
		{"azure ssh", "ssh://git@ssh.dev.azure.com:22/v3/org/project/repo.git", HostUnknown, Hosting{HostAzure, "https://dev.azure.com/org/project/_git/repo"}},
		{"gitea", "https://gitea.com/owner/repo.git", HostUnknown, Hosting{HostGitea, "https://gitea.com/owner/repo"}},
		{"codeberg", "git@codeberg.org:owner/repo.git", HostUnknown, Hosting{HostGitea, "https://codeberg.org/owner/repo"}},
		{"forgejo", "https://code.forgejo.org/owner/repo.git", HostUnknown, Hosting{HostGitea, "https://code.forgejo.org/owner/repo"}},
		{"self-hosted gitlab", "ssh://git@code.example:8443/group/sub/repo.git", HostGitLab, Hosting{HostGitLab, "https://code.example:8443/group/sub/repo"}},
		{"self-hosted gitea", "http://code.example:3000/forge/owner/repo", HostGitea, Hosting{HostGitea, "http://code.example:3000/forge/owner/repo"}},
		{"ipv6 scp", "git@[2001:db8::1]:owner/repo.git", HostUnknown, Hosting{HostUnknown, "https://[2001:db8::1]/owner/repo"}},
		{"unknown", "user@code.example:owner/repo.git", HostUnknown, Hosting{HostUnknown, "https://code.example/owner/repo"}},
		{"exact host match", "https://github.com.other.example/owner/repo", HostUnknown, Hosting{HostUnknown, "https://github.com.other.example/owner/repo"}},
		{"user is not host", "https://github.com@code.example/owner/repo", HostUnknown, Hosting{HostUnknown, "https://code.example/owner/repo"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, ok := ParseHosting(test.remote, test.hint); !ok || got != test.want {
				t.Errorf("ParseHosting(%q, %d) = %+v, %v, want %+v, true", test.remote, test.hint, got, ok, test.want)
			}
		})
	}
}

func TestParseHostingInvalid(t *testing.T) {
	for _, remote := range []string{
		"", "/owner/repo.git", "../owner/repo.git", "C:/owner/repo.git", `C:\owner\repo.git`,
		"file:///owner/repo.git", "ftp://github.com/owner/repo.git", "https:///owner/repo.git",
		"https://github.com", "https://github.com/owner", "https://github.com/owner/repo/commit/main",
		"https://github.com:/owner/repo", "https://github.com:65536/owner/repo", "https://[github.com]/owner/repo",
		"https://github.com//owner/repo", "https://github.com/owner/%2e%2e/repo",
		"https://github.com/owner%2Frepo", "https://github.com/owner/repo%5cfoo", "https://github.com/owner/repo%0a",
		"https://gitlab.com/group/repo/-/some/route", "https://dev.azure.com/org/project/_git",
		"git@ssh.dev.azure.com:v2/org/project/repo", "git@ssh.dev.azure.com:v3/org/project",
	} {
		if got, ok := ParseHosting(remote, HostUnknown); ok || got != (Hosting{}) {
			t.Errorf("ParseHosting(%q) = %+v, %v, want zero and false", remote, got, ok)
		}
	}
}

func TestHostingLinks(t *testing.T) {
	for _, test := range []struct {
		kind HostKind
		base string
		file string
		one  string
		many string
		sha  string
		pr   string
	}{
		{HostGitHub, "https://github.com/user/repo", "/blob/feature/ui", "#L10", "#L10-L20", "/commit/abc123", "/compare/main...feature/ui?expand=1"},
		{HostGitLab, "https://gitlab.com/group/sub/repo", "/-/blob/feature/ui", "#L10", "#L10-20", "/-/commit/abc123", "/-/compare/main...feature/ui"},
		{HostBitbucket, "https://bitbucket.org/user/repo", "/src/feature%2Fui", "#lines-10", "#lines-10:20", "/commits/abc123", "/branches/compare/feature%2Fui%0Dmain"},
		{HostGitee, "https://gitee.com/user/repo", "/blob/feature/ui", "#L10", "#L10-20", "/commit/abc123", "/compare/main...feature/ui"},
		{HostGitea, "https://codeberg.org/user/repo", "/src/branch/feature/ui", "#L10", "#L10-L20", "/commit/abc123", "/compare/main...feature/ui"},
	} {
		t.Run(test.base, func(t *testing.T) {
			h := Hosting{Kind: test.kind, Base: test.base}
			wantFile := test.base + test.file + "/dir/a%20b%23%3F%25.go"
			for _, selection := range []struct {
				start, end int
				fragment   string
			}{
				{9, 20, test.many}, {9, 10, test.one}, {9, 9, ""}, {10, 9, ""}, {-1, 2, ""},
			} {
				got := h.FileURL("feature/ui", "dir/a b#?%.go", selection.start, selection.end)
				if want := wantFile + selection.fragment; got != want {
					t.Errorf("FileURL selection [%d,%d) = %q, want %q", selection.start, selection.end, got, want)
				}
			}
			if got := h.CommitURL("abc123"); got != test.base+test.sha {
				t.Errorf("CommitURL = %q, want %q", got, test.base+test.sha)
			}
			if got := h.CompareURL("main", "refs/heads/feature/ui"); got != test.base+test.pr {
				t.Errorf("CompareURL = %q, want %q", got, test.base+test.pr)
			}
		})
	}
}

func TestHostingAzureLinks(t *testing.T) {
	h := Hosting{Kind: HostAzure, Base: "https://dev.azure.com/org/A%20Project/_git/repo"}
	file := "dir/a b#?&line=99.go"
	for _, test := range []struct {
		ref, version string
		start, end   int
		lines        url.Values
	}{
		{"refs/heads/feature/a&b", "GBfeature/a&b", 9, 20, url.Values{"line": {"10"}, "lineEnd": {"20"}}},
		{"refs/tags/release/v1", "GTrelease/v1", 9, 10, url.Values{"line": {"10"}}},
		{strings.Repeat("0", 40), "GC" + strings.Repeat("0", 40), 5, 5, url.Values{}},
	} {
		t.Run(test.ref, func(t *testing.T) {
			test.lines.Set("path", "/"+file)
			test.lines.Set("version", test.version)
			checkHostingQuery(t, h.FileURL(test.ref, file, test.start, test.end), h.Base, test.lines)
		})
	}
	checkHostingQuery(t, h.CompareURL("refs/heads/release/v1", "feature/a&targetRef=other"), h.Base+"/pullrequestcreate",
		url.Values{"sourceRef": {"feature/a&targetRef=other"}, "targetRef": {"release/v1"}})
	if got := h.CommitURL("abc123"); got != h.Base+"/commit/abc123" {
		t.Errorf("CommitURL = %q, want %q", got, h.Base+"/commit/abc123")
	}
}

func checkHostingQuery(t *testing.T, link, wantBase string, wantQuery url.Values) {
	t.Helper()
	base, _, _ := strings.Cut(link, "?")
	u, err := url.Parse(link)
	if err != nil || base != wantBase || u.Fragment != "" || !reflect.DeepEqual(u.Query(), wantQuery) {
		t.Errorf("link = %q, parse err = %v, want %q with query %v", link, err, wantBase, wantQuery)
	}
}

func TestHostingGiteaRevisions(t *testing.T) {
	h := Hosting{Kind: HostGitea, Base: "https://codeberg.org/user/repo"}
	for ref, want := range map[string]string{
		"refs/heads/feature/ui": "/src/branch/feature/ui/file.go",
		"refs/tags/release/v1":  "/src/tag/release/v1/file.go",
		strings.Repeat("0", 40): "/src/commit/" + strings.Repeat("0", 40) + "/file.go",
	} {
		if got := h.FileURL(ref, "file.go", 0, 0); got != h.Base+want {
			t.Errorf("FileURL(%q) = %q, want %q", ref, got, h.Base+want)
		}
	}
}

func TestHostingMarkdownSelection(t *testing.T) {
	for _, test := range []struct {
		host                 Hosting
		route, selectedQuery string
	}{
		{Hosting{HostGitHub, "https://github.com/user/repo"}, "/blob/main/", "?plain=1"},
		{Hosting{HostGitea, "https://codeberg.org/user/repo"}, "/src/branch/main/", "?display=source"},
		{Hosting{HostGitLab, "https://gitlab.com/user/repo"}, "/-/blob/main/", ""},
	} {
		for _, file := range []struct {
			path     string
			markdown bool
		}{
			{"docs/README.md", true}, {"docs/BUILD.MARKDOWN", true}, {"file.go", false}, {"file.md.bak", false},
		} {
			base := test.host.Base + test.route + file.path
			wantSelection := base + "#L1"
			if file.markdown {
				wantSelection = base + test.selectedQuery + "#L1"
			}
			if got := test.host.FileURL("main", file.path, 0, 1); got != wantSelection {
				t.Errorf("FileURL(%q) with selection = %q, want %q", file.path, got, wantSelection)
			}
			if got := test.host.FileURL("main", file.path, 0, 0); got != base {
				t.Errorf("FileURL(%q) without selection = %q, want %q", file.path, got, base)
			}
		}
	}
}

func TestHostingInvalidLinks(t *testing.T) {
	h := Hosting{Kind: HostGitHub, Base: "https://github.com/owner/repo"}
	for _, path := range []string{"", ".", "../file", "dir/../file", "//other/file", "dir//file", `dir\file`} {
		if got := h.FileURL("main", path, 0, 1); got != "" {
			t.Errorf("FileURL for invalid path %q = %q", path, got)
		}
	}
	for _, ref := range []string{"", "../main", "main...other", "owner:head", "main\r other"} {
		if got := h.CompareURL("main", ref); got != "" {
			t.Errorf("CompareURL for invalid ref %q = %q", ref, got)
		}
	}
	if got := h.CommitURL("abc123/../main"); got != "" {
		t.Errorf("CommitURL for invalid commit = %q", got)
	}
	for _, location := range []Hosting{
		{},
		{HostUnknown, "https://code.example/owner/repo"},
		{HostGitHub, "javascript:alert(1)"},
		{HostGitHub, "https://user:secret@github.com/owner/repo"},
		{HostGitHub, "https://github.com/owner/repo?redirect=https://evil.example"},
		{HostGitHub, "https://github.com/owner/repo#/owner"},
		{HostGitHub, "https://github.com/owner/%2e%2e/repo"},
	} {
		if file, commit, compare := location.FileURL("main", "file.go", 0, 1), location.CommitURL("abc123"), location.CompareURL("main", "topic"); file != "" || commit != "" || compare != "" {
			t.Errorf("invalid location %+v returned file %q, commit %q, compare %q", location, file, commit, compare)
		}
	}
}
