package lspinstall

import "testing"

func TestDetectPlatform(t *testing.T) {
	for _, test := range []struct {
		os, arch, key string
		musl          bool
	}{
		{"linux", "amd64", "linux/amd64/gnu", false},
		{"linux", "arm64", "linux/arm64/musl", true},
		{"darwin", "arm64", "darwin/arm64", false},
		{"windows", "amd64", "windows/amd64", false},
	} {
		t.Run(test.key, func(t *testing.T) {
			probe := func() bool {
				if test.os != "linux" {
					t.Fatal("detected libc on a non-Linux platform")
				}
				return test.musl
			}
			if key := detectPlatform(test.os, test.arch, probe).key(); key != test.key {
				t.Errorf("platform key = %q, want %q", key, test.key)
			}
		})
	}
}
