package lspinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/lsp"
)

func TestManifest(t *testing.T) {
	if len(manifest) != len(lsp.Builtin())+1 || manifest["node"].kind != kindArchive {
		t.Fatal("manifest must include each built-in LSP and Node")
	}
	for _, server := range lsp.Builtin() {
		if _, ok := manifest[server.Name]; !ok {
			t.Errorf("missing built-in %q", server.Name)
		}
	}
	for name, spec := range manifest {
		t.Run(name, func(t *testing.T) {
			if spec.version == "" {
				t.Error("missing version")
			}
			switch spec.kind {
			case kindArchive:
				if len(spec.assets) == 0 {
					t.Error("missing archives")
				}
				for platform, a := range spec.assets {
					t.Run(platform, func(t *testing.T) { checkManifestAsset(t, a) })
				}
			case kindNPM:
				if spec.entry == "" || spec.minNode == "" || len(spec.packages) == 0 {
					t.Error("missing npm packages, script or minimum Node version")
				}
				for _, pkg := range spec.packages {
					if name, version, ok := strings.Cut(pkg, "@"); !ok || name == "" || version == "" {
						t.Errorf("unpinned npm package %q", pkg)
					}
				}
			case kindGo:
			default:
				t.Errorf("unexpected install kind %d", spec.kind)
			}
		})
	}
}

func checkManifestAsset(t *testing.T, a asset) {
	t.Helper()
	u, err := url.Parse(a.url)
	if err != nil || u.Scheme != "https" || u.Host == "" || a.size <= 0 {
		t.Errorf("invalid archive URL or size in %+v", a)
	}
	if hash, err := hex.DecodeString(a.sha256); err != nil || len(hash) != sha256.Size {
		t.Errorf("invalid SHA-256 %q", a.sha256)
	}
	if _, err := archivePath(a.executable); err != nil {
		t.Error(err)
	}
	switch a.format {
	case "gz", "zip", "tar.gz":
	default:
		t.Errorf("invalid archive format %q", a.format)
	}
}
