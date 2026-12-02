package gitmulti

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestMovedSubmodules(t *testing.T) {
	before := []gitx.Submodule{
		{Path: "deps/changed", Recorded: "a"},
		{Path: "deps/same", Recorded: "b"},
		{Path: "deps/excluded", Recorded: "c"},
		{Path: "deps/deleted", Recorded: "d"},
		{Path: "deps/current", Recorded: "e"},
		{Path: "deps/conflict", Recorded: "f"},
	}
	after := []gitx.Submodule{
		{Path: "deps/changed", Recorded: "b", Checked: "a"},
		{Path: "deps/same", Recorded: "b", Checked: "a"},
		{Path: "deps/excluded", Recorded: "d", Checked: "c"},
		{Path: "deps/added", Recorded: "e"},
		{Path: "deps/current", Recorded: "f", Checked: "f"},
		{Path: "deps/conflict", Checked: "f"},
	}
	excluded := []string{"deps/excluded", `deps\changed`}
	if got := MovedSubmodules(before, after, excluded); !slices.Equal(got, []string{"deps/changed", "deps/added"}) {
		t.Errorf("moved submodules = %v", got)
	}
}

func TestSubmoduleDrift(t *testing.T) {
	git := newTestGit(t)
	repo := newTestRepo(t, git)
	base := commitSharedFile(t, git, repo, "base")
	ahead := commitSharedFile(t, git, repo, "ahead")
	testGit(t, git, repo.Root(), "switch", "-c", "other", base)
	other := commitSharedFile(t, git, repo, "other")
	for _, tt := range []struct {
		name, recorded, checked string
		want                    Drift
	}{
		{"ahead", base, ahead, DriftAhead},
		{"behind", ahead, base, DriftBehind},
		{"diverged", ahead, other, DriftDiverged},
		{"missing", strings.Repeat("0", len(base)), ahead, DriftUnknown},
		{"uninitialized", base, "", DriftUnknown},
		{"conflict", "", ahead, DriftUnknown},
		{"both empty", "", "", DriftUnknown},
		{"same", base, base, DriftNone},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sub := repo
			if tt.recorded == "" || tt.checked == "" || tt.recorded == tt.checked {
				sub = nil // These cases must not invoke Git.
			}
			got, err := SubmoduleDrift(t.Context(), sub, tt.recorded, tt.checked)
			if err != nil || got != tt.want {
				t.Errorf("drift = %v, %v, want %v", got, err, tt.want)
			}
		})
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := SubmoduleDrift(ctx, repo, base, ahead); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled drift = %v, want context.Canceled", err)
	}
}
