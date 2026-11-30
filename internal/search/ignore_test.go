package search

import "testing"

func TestListingIgnoreRules(t *testing.T) {
	root := t.TempDir()
	writeListingFile(t, root, ".gitignore", "# comment\r\n\n"+
		"*.tmp\n"+
		"!keep.tmp\n"+
		"/root.txt\n"+
		"side/anchored.txt\n"+
		"build/\n"+
		"!build/wanted.txt\n"+
		"logs/**\n"+
		"!logs/wanted.txt\n"+
		"!logs/bin/wanted.txt\n"+
		"a/**/b\n"+
		"**/deep.txt\n"+
		"\\#notice\n"+
		"\\!important\n"+
		"plain.txt   \n"+
		"space.txt\\  \n"+
		"range[!12].txt\n"+
		"file?.[ch]\n"+
		"literal{brace,other}\n")
	writeListingFile(t, root, "build/.ignore", "!wanted.txt\n")
	writeListingFile(t, root, "pkg/.gitignore", "!all.tmp\npinned\n")
	writeListingFile(t, root, "pkg/.ignore", "!pinned\n*.o\n")
	matcher, err := newIgnoreMatcher(root, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := matcher.close(); err != nil {
			t.Error(err)
		}
	})

	tests := []struct {
		rel  string
		dir  bool
		want bool
	}{
		{"comment", false, false},
		{"pkg/all.tmp", false, false},
		{"pkg/other.tmp", false, true},
		{"nested/keep.tmp", false, false},
		{"root.txt", false, true},
		{"nested/root.txt", false, false},
		{"side/anchored.txt", false, true},
		{"nested/side/anchored.txt", false, false},
		{"build", false, false},
		{"build", true, true},
		{"build/wanted.txt", false, true},
		{"nested/build/wanted.txt", false, true},
		{"logs", true, false},
		{"logs/wanted.txt", false, false},
		{"logs/bin/wanted.txt", false, true},
		{"a/b", false, true},
		{"a/x/y/b", false, true},
		{"other/a/b", false, false},
		{"deep.txt", false, true},
		{"nested/deep.txt", false, true},
		{"#notice", false, true},
		{"!important", false, true},
		{"plain.txt", false, true},
		{"plain.txt ", false, false},
		{"space.txt ", false, true},
		{"space.txt", false, false},
		{"rangex.txt", false, true},
		{"range1.txt", false, false},
		{"file1.c", false, true},
		{"literal{brace,other}", false, true},
		{"literalbrace", false, false},
		{"pkg/pinned", false, false},
		{"pkg/generated.o", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.rel, func(t *testing.T) {
			got, err := matcher.ignored(tt.rel, tt.dir)
			if err != nil || got != tt.want {
				t.Fatalf("ignored = %t, %v; want %t, nil", got, err, tt.want)
			}
		})
	}
}
