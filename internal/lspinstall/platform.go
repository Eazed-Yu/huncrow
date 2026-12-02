package lspinstall

import "path/filepath"

// Platform selects a release for a Go OS/architecture pair. Linux additionally
// uses Libc ("gnu" or "musl"). Treat a Platform shared across goroutines as immutable.
type Platform struct {
	GOOS, GOARCH, Libc string
}

func detectPlatform(goos, goarch string, isMusl func() bool) Platform {
	p := Platform{GOOS: goos, GOARCH: goarch}
	if goos == "linux" {
		p.Libc = "gnu"
		if isMusl() {
			p.Libc = "musl"
		}
	}
	return p
}

func hasMuslLoader() bool {
	loaders, _ := filepath.Glob("/lib/ld-musl-*.so.1")
	return len(loaders) != 0
}

func (p Platform) key() string {
	key := p.GOOS + "/" + p.GOARCH
	if p.GOOS == "linux" {
		key += "/" + p.Libc
	}
	return key
}
