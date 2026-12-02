package lspinstall

import (
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/lsp"
)

func TestManifest(t *testing.T) {
	node, ok := manifest["node"]
	if len(manifest) != len(lsp.Builtin())+3 || !ok || node.kind != kindArchive {
		t.Fatal("manifest must include each built-in LSP, Node and the two ACP adapters")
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
					if separator := strings.LastIndexByte(pkg, '@'); separator <= 0 || separator == len(pkg)-1 {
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

func TestClaudeACPManifest(t *testing.T) {
	const name = "claude-agent-acp"
	spec, ok := manifest[name]
	if !ok || spec.kind != kindArchive || spec.version != "0.114.0" {
		t.Fatalf("%s manifest entry = %+v, present = %v", name, spec, ok)
	}
	cases := []struct {
		platform            Platform
		archive, executable string
	}{
		{Platform{"darwin", "arm64", ""}, "darwin-arm64.zip", name},
		{Platform{"darwin", "amd64", ""}, "darwin-x64.zip", name},
		{Platform{"linux", "arm64", "gnu"}, "linux-arm64.tar.gz", name},
		{Platform{"linux", "amd64", "gnu"}, "linux-x64.tar.gz", name},
		{Platform{"linux", "arm64", "musl"}, "linux-arm64-musl.tar.gz", name},
		{Platform{"linux", "amd64", "musl"}, "linux-x64-musl.tar.gz", name},
		{Platform{"windows", "arm64", ""}, "windows-arm64.zip", name + ".exe"},
		{Platform{"windows", "amd64", ""}, "windows-x64.zip", name + ".exe"},
	}
	if len(spec.assets) != len(cases) {
		t.Fatalf("%s has %d assets, want %d", name, len(spec.assets), len(cases))
	}
	root := t.TempDir()
	for _, tc := range cases {
		t.Run(tc.platform.key(), func(t *testing.T) {
			a := spec.assets[tc.platform.key()]
			if path.Base(a.url) != name+"-"+tc.archive || a.executable != tc.executable || !strings.HasSuffix(tc.archive, "."+a.format) {
				t.Fatalf("incorrect platform asset: %+v", a)
			}
			in := New(Options{Root: root, Platform: tc.platform})
			if got := in.Available(name); got != (Availability{Supported: true, Version: spec.version, Size: a.size}) {
				t.Errorf("%s availability = %+v", name, got)
			}
		})
	}
	in := New(Options{Root: root, Platform: Platform{"linux", "riscv64", "gnu"}})
	if got := in.Available(name); got.Supported || got.Reason != ReasonUnsupportedPlatform {
		t.Errorf("unsupported %s availability = %+v", name, got)
	}
}

func TestNPMCodexAdapterCommand(t *testing.T) {
	const name = "codex-acp"
	in, _, node := newInstallerNPMTest(t, "v24.0.0")
	in.packages[name] = manifest[name]
	cli := filepath.Join(filepath.Dir(node), "node_modules", "npm", "bin", "npm-cli.js")
	if err := writeInstallerTestFile(cli, []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	available := in.Available(name)
	if !available.Supported || available.Size != 0 || available.Version != "2.13.0" {
		t.Fatalf("%s availability = %+v", name, available)
	}
	installed, err := in.Install(t.Context(), name, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(in.root, name, "2.13.0")
	assertNPMInvocation(t, readInstallerInvocation(t, dir), node, cli, []string{"@agentclientprotocol/codex-acp@2.13.0"})
	want := []string{node, filepath.Join(dir, filepath.FromSlash(testCodexNPMEntry))}
	if !slices.Equal(installed.Command, want) {
		t.Fatalf("installed command = %q, want %q", installed.Command, want)
	}
	saved, ok := in.Installed(name)
	if !ok || saved.Version != installed.Version || !slices.Equal(saved.Command, want) {
		t.Fatalf("saved installation = %+v, present = %v", saved, ok)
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
