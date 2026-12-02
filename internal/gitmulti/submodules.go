package gitmulti

import (
	"context"
	"errors"

	"github.com/Licoy/huncrow/internal/gitx"
)

// MovedSubmodules returns paths whose recorded commit changed and still
// needs checking out, in after order. Paths in exclude are left out. It can
// be called from any goroutine with read-only inputs.
func MovedSubmodules(before, after []gitx.Submodule, exclude []string) []string {
	recorded := make(map[string]string, len(before))
	for _, module := range before {
		recorded[module.Path] = module.Recorded
	}
	excluded := make(map[string]bool, len(exclude))
	for _, path := range exclude {
		excluded[path] = true
	}
	var moved []string
	for _, module := range after {
		if !excluded[module.Path] && module.Recorded != "" && module.Recorded != recorded[module.Path] && module.Recorded != module.Checked {
			moved = append(moved, module.Path)
		}
	}
	return moved
}

// Drift describes a submodule's checkout relative to the parent's recorded
// commit. It can be shared by value.
type Drift int

const (
	DriftNone Drift = iota
	DriftAhead
	DriftBehind
	DriftDiverged
	DriftUnknown
)

// SubmoduleDrift reports the ancestry relationship between the checkout and
// the recorded commit using the submodule's repository. It can be called from
// any goroutine. A missing commit gives DriftUnknown so callers can fetch it.
func SubmoduleDrift(ctx context.Context, sub *gitx.Repo, recorded, checked string) (Drift, error) {
	if recorded == "" || checked == "" {
		return DriftUnknown, nil
	}
	if recorded == checked {
		return DriftNone, nil
	}
	ahead, err := sub.IsAncestor(ctx, recorded, checked)
	if errors.Is(err, gitx.ErrUnknownRev) {
		return DriftUnknown, nil
	}
	if err != nil {
		return DriftUnknown, err
	}
	if ahead {
		return DriftAhead, nil
	}
	behind, err := sub.IsAncestor(ctx, checked, recorded)
	if errors.Is(err, gitx.ErrUnknownRev) {
		return DriftUnknown, nil
	}
	if err != nil {
		return DriftUnknown, err
	}
	if behind {
		return DriftBehind, nil
	}
	return DriftDiverged, nil
}
