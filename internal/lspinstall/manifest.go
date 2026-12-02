package lspinstall

type installKind int

const (
	kindArchive installKind = iota
	kindNPM
	kindGo
)

type packageSpec struct {
	version        string
	kind           installKind
	assets         map[string]asset
	packages       []string
	entry, minNode string
}

type asset struct {
	url, sha256, format, executable string
	size                            int64
}

const (
	rustAnalyzerVersion = "2026-11-30"
	clangdVersion       = "23.1.0"
	nodeVersion         = "v26.14.0"
	pyrightVersion      = "1.1.414"
	tsServerVersion     = "6.1.0"
	typescriptVersion   = "6.0.3"
)

// Archive digests come from the GitHub release asset metadata or Node's
// SHASUMS256.txt. npm versions, scripts, and engines come from the npm registry.
var manifest = map[string]packageSpec{
	"rust-analyzer": {
		version: rustAnalyzerVersion,
		kind:    kindArchive,
		assets: map[string]asset{
			"darwin/arm64":    rustAnalyzerAsset("aarch64-apple-darwin", "gz", "rust-analyzer", "117f70bf115bb3a280606e1b38d72ebf3782c8ba47d1ed1c71c58d302c2f047a", 14382831),
			"darwin/amd64":    rustAnalyzerAsset("x86_64-apple-darwin", "gz", "rust-analyzer", "99e52ed45f12012fd008b3060c03613aecf27088fcf7f7cad40fcd6a6b675e41", 15061747),
			"linux/amd64/gnu": rustAnalyzerAsset("x86_64-unknown-linux-gnu", "gz", "rust-analyzer", "15adb90cfe2abc96b96806de31f644e3230cc47e632c3da9af1912d0f53f1ba7", 15754079),
			"linux/amd64/musl": rustAnalyzerAsset("x86_64-unknown-linux-musl", "gz", "rust-analyzer",
				"d251baae7b884360a6c0b40c9c1b15292936686c06183624a26b1742c9bd7f2a", 15857756),
			"linux/arm64/gnu": rustAnalyzerAsset("aarch64-unknown-linux-gnu", "gz", "rust-analyzer", "963b8bbe50952e433ac93d9158050605b6453953aa8ad729d1b6d2930f644fc7", 15192179),
			"windows/amd64":   rustAnalyzerAsset("x86_64-pc-windows-msvc", "zip", "rust-analyzer.exe", "54c1103bd2e9fa94a9814aebd053f0dd9a80a3b260830e5333ce448cbfc18a61", 18174482),
			"windows/arm64":   rustAnalyzerAsset("aarch64-pc-windows-msvc", "zip", "rust-analyzer.exe", "07abc1db32bb3886c4c46a25f2cdb7a126ea13c7cb6c13b37bc8ea53f698c67b", 16264612),
		},
	},
	"clangd": {
		version: clangdVersion,
		kind:    kindArchive,
		assets: map[string]asset{
			"darwin/arm64":    clangdMacAsset,
			"darwin/amd64":    clangdMacAsset,
			"linux/amd64/gnu": clangdAsset("linux", "clangd", "e53b1a96196095faedb7642cf64964f7fb9ad4a0c1f00dd2c172a3d9dcbafdfd", 117949007),
			"windows/amd64":   clangdAsset("windows", "clangd.exe", "23412a240756a162e7b98a282f36aa2a23a88db5ce16a0cbc4fef7253768c810", 29690805),
		},
	},
	"pyright": {
		version:  pyrightVersion,
		kind:     kindNPM,
		packages: []string{"pyright@" + pyrightVersion},
		entry:    "node_modules/pyright/langserver.index.js",
		minNode:  "14.0.0",
	},
	"typescript-language-server": {
		version:  tsServerVersion,
		kind:     kindNPM,
		packages: []string{"typescript-language-server@" + tsServerVersion, "typescript@" + typescriptVersion},
		entry:    "node_modules/typescript-language-server/lib/cli.mjs",
		minNode:  "22.22.2",
	},
	"gopls": {
		version: "v0.24.0",
		kind:    kindGo,
	},
	"node": {
		version: nodeVersion,
		kind:    kindArchive,
		assets: map[string]asset{
			"darwin/arm64":     nodeAsset("darwin-arm64", "tar.gz", "bin/node", "1c65aaa7d4f1a86e3448f09c536ea45f6e23e2ef472390eee080e9a8deb9a1fe", 58318372),
			"darwin/amd64":     nodeAsset("darwin-x64", "tar.gz", "bin/node", "beb83702da2b17cef03a9b714ece776ccdc4cc424c21d6403e4f5d12d9a74ce8", 59814130),
			"linux/amd64/gnu":  nodeAsset("linux-x64", "tar.gz", "bin/node", "a7fa9204c3f21869de0e3e6658ad8fbd119ade99de373d5791c3b72a7f34341c", 63855950),
			"linux/amd64/musl": nodeAsset("linux-x64-musl", "tar.gz", "bin/node", "aa2362a7060d38d68e42eec92b6044117a447b1435053d0d7a732584520fc75f", 62538603),
			"linux/arm64/gnu":  nodeAsset("linux-arm64", "tar.gz", "bin/node", "206121672327663b8b41d73a3a72bd412f4e5d336aad55cbdb3abe4af06787c7", 63136600),
			"windows/amd64":    nodeAsset("win-x64", "zip", "node.exe", "3a86e25cddbf8d669289f91130c59ba6b0d4a0f4726a5a1d85f26ea50806920c", 41097160),
			"windows/arm64":    nodeAsset("win-arm64", "zip", "node.exe", "0ac064b041fe012ca8f95ee97f021f1d9538bb01b891d069a26a1874d1a17c20", 36824372),
		},
	},
}

// The release workflow builds one universal Mach-O with x86_64 and arm64.
var clangdMacAsset = clangdAsset("mac", "clangd", "1082e6638223b785ca2daf0939f13afcd0bb95c84ee9a4bbaff4745365159253", 100060151)

func rustAnalyzerAsset(triple, format, executable, digest string, size int64) asset {
	const prefix = "https://github.com/rust-lang/rust-analyzer/releases/download/" + rustAnalyzerVersion + "/rust-analyzer-"
	return asset{prefix + triple + "." + format, digest, format, executable, size}
}

func clangdAsset(platform, executable, digest string, size int64) asset {
	const prefix = "https://github.com/clangd/clangd/releases/download/" + clangdVersion + "/clangd-"
	return asset{prefix + platform + "-" + clangdVersion + ".zip", digest, "zip", "clangd_" + clangdVersion + "/bin/" + executable, size}
}

func nodeAsset(platform, format, executable, digest string, size int64) asset {
	const prefix = "https://nodejs.org/dist/" + nodeVersion + "/"
	base := "node-" + nodeVersion + "-" + platform
	return asset{prefix + base + "." + format, digest, format, base + "/" + executable, size}
}
