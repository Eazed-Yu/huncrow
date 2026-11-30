package markdown

import (
	"path/filepath"
	"testing"
)

func TestIsMarkdownPath(t *testing.T) {
	for _, tc := range []struct {
		path string
		want bool
	}{
		{"guide.md", true},
		{"guide.MARKDOWN", true},
		{"docs/guide.MdOwN", true},
		{`C:\docs\guide.mKd`, true},
		{`\\host\share\guide.MDX`, true},
		{"guide.md.txt", false},
		{"guide.mkdw", false},
		{"document", false},
		{"dir.md/readme", false},
		{`dir.md\readme`, false},
		{"", false},
	} {
		if got := IsMarkdownPath(tc.path); got != tc.want {
			t.Errorf("IsMarkdownPath(%q) = %t, want %t", tc.path, got, tc.want)
		}
	}
}

func TestResolveAsset(t *testing.T) {
	const doc = "/work/docs/intro.md"
	const windowsDoc = `C:\work\docs\intro.md`
	const uncDoc = `\\host\share\docs\intro.md`
	for _, tc := range []struct {
		name, doc, src string
		kind           AssetKind
		target         string
	}{
		{"empty target", doc, " \t\n ", AssetLocal, ""},
		{"query without path", doc, "?raw=1#preview", AssetLocal, ""},
		{"empty angle target", doc, `<> "empty"`, AssetLocal, ""},
		{"anchor", doc, ` #Using%20This+API 'Title' `, AssetAnchor, "Using%20This+API"},
		{"empty anchor", doc, "#", AssetAnchor, ""},
		{"http", doc, "http://example.com/img/a.png?raw=1#preview", AssetRemote, "http://example.com/img/a.png?raw=1#preview"},
		{"remote with title", doc, ` HTTPS://example.com/a?raw=1#one "A \"title\"" `, AssetRemote, "https://example.com/a?raw=1#one"},
		{"remote with encoded path", doc, `<https://example.com/a b?q=1%232#two> 'Title'`, AssetRemote, "https://example.com/a%20b?q=1%232#two"},
		{"empty query and fragment", doc, "https://example.com/?#", AssetRemote, "https://example.com/?#"},
		{"mailto", doc, "mailto:user@example.com?subject=Hi#topic", AssetRemote, "mailto:user@example.com?subject=Hi#topic"},
		{"data", doc, "data:image/gif;base64,abc==", AssetRemote, "data:image/gif;base64,abc=="},
		{"custom scheme", doc, "git+SSH://example.com/project", AssetRemote, "git+ssh://example.com/project"},
		{"invalid remote url", doc, `https://example.com/%zz "broken link"`, AssetRemote, "https://example.com/%zz"},
		{"local absolute", doc, "/var/./images/../logo.png?raw=1#preview", AssetLocal, "/var/logo.png"},
		{"relative to document", doc, "../assets/./logo.png", AssetLocal, "/work/assets/logo.png"},
		{"relative document", "docs/intro.md", "../logo.png", AssetLocal, "logo.png"},
		{"relative path uses host separators", "docs/intro.md", "assets/logo.png", AssetLocal, filepath.Join("docs", "assets", "logo.png")},
		{"relative backslashes with posix document", doc, `.\assets\logo.png`, AssetLocal, "/work/docs/assets/logo.png"},
		{"angle path with spaces", doc, `<../assets/my icon.png> (Logo)`, AssetLocal, "/work/assets/my icon.png"},
		{"path with parentheses", doc, `./icon (v1).png (Title \(literal\))`, AssetLocal, "/work/docs/icon (v1).png"},
		{"local percent-encoded space", doc, "./img/a%20b.png?raw=1#preview", AssetLocal, "/work/docs/img/a b.png"},
		{"escaped URL characters", doc, "assets/a%23b%3Fc+%2Bd.png?raw=1#preview", AssetLocal, "/work/docs/assets/a#b?c++d.png"},
		{"encoded hash at start", doc, "%23logo.png", AssetLocal, "/work/docs/#logo.png"},
		{"invalid local escape", doc, "icon%zz.png#preview", AssetLocal, "/work/docs/icon%zz.png"},
		{"windows absolute", doc, `D:\Pictures\..\logo.png?raw=1#preview`, AssetLocal, `D:\logo.png`},
		{"windows absolute with slashes", doc, "d:/Pictures/./logo.png", AssetLocal, `d:\Pictures\logo.png`},
		{"windows relative", windowsDoc, "../assets/./logo.png", AssetLocal, `C:\work\assets\logo.png`},
		{"windows relative backslashes", windowsDoc, `..\assets\logo.png`, AssetLocal, `C:\work\assets\logo.png`},
		{"windows rooted", windowsDoc, `\assets\logo.png`, AssetLocal, `C:\assets\logo.png`},
		{"windows same drive relative", windowsDoc, `c:logo.png`, AssetLocal, `c:\work\docs\logo.png`},
		{"windows other drive relative", windowsDoc, `D:logo.png`, AssetLocal, `D:logo.png`},
		{"posix absolute with windows document", windowsDoc, "/var/./logo.png", AssetLocal, "/var/logo.png"},
		{"unc absolute", doc, `\\host\share\images\..\logo.png`, AssetLocal, `\\host\share\logo.png`},
		{"unc forward slashes", doc, "//host/share/images/../logo.png", AssetLocal, `\\host\share\logo.png`},
		{"unc bare share", doc, `\\host\share`, AssetLocal, `\\host\share`},
		{"relative to bare unc share", `\\host\share`, "assets/logo.png", AssetLocal, `\\host\share\assets\logo.png`},
		{"unc cannot leave share", uncDoc, "../../logo.png", AssetLocal, `\\host\share\logo.png`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kind, target := ResolveAsset(tc.doc, tc.src)
			if kind != tc.kind || target != tc.target {
				t.Errorf("ResolveAsset(%q, %q) = (%v, %q), want (%v, %q)", tc.doc, tc.src, kind, target, tc.kind, tc.target)
			}
		})
	}
}
