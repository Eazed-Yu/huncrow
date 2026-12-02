package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/document"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type conflictResolution int

const (
	resolveConflictOurs conflictResolution = iota
	resolveConflictTheirs
	markConflictResolved
	resolveConflictContent
)

func (w *Workbench) resolveGitConflicts(paths []string, mode conflictResolution, force bool) {
	rs := w.git.repoState
	if len(paths) == 0 || rs.writeBlocked() {
		return
	}
	for _, rel := range paths {
		if !rs.byRel[rel].Conflict {
			return
		}
	}
	gen, head, op := rs.gen, rs.status.Head, rs.status.Operation
	run := func() {
		if !w.git.repoIsCurrent(rs, gen) || head != rs.status.Head || op != rs.status.Operation || rs.writeBlocked() {
			return
		}
		w.writeConflictResolution(paths, mode, force)
	}
	if mode != markConflictResolved {
		for _, t := range w.tabs {
			if t.merge != nil && t.dirty() && slices.Contains(paths, t.merge.rel) {
				w.ask = &askRequest{open: true, title: locales.GitMergeDiscardTitle(), body: locales.GitMergeDiscardHint(),
					confirm: locales.ActionDontSave(), danger: true, do: run}
				return
			}
		}
	}
	run()
}

func (w *Workbench) writeConflictResolution(paths []string, mode conflictResolution, force bool) {
	rs := w.git.repoState
	gen, before, fallback := rs.gen, rs.conflicts, w.fallbackEncoding()
	head, op := rs.status.Head, rs.status.Operation
	var mergeTabs []*docTab
	for _, t := range w.tabs {
		if t.merge != nil && t.merge.gen == gen && slices.Contains(paths, t.merge.rel) {
			t.merge.saving = true
			mergeTabs = append(mergeTabs, t)
		}
	}
	w.startGitMutationFor(rs, "resolve", false, func(ctx context.Context, r *gitx.Repo) error {
		switch mode {
		case resolveConflictOurs:
			return r.ResolveOurs(ctx, paths...)
		case resolveConflictTheirs:
			return r.ResolveTheirs(ctx, paths...)
		default:
			if !force {
				if err := verifyConflictMarkerEncodings(ctx, r, paths, fallback); err != nil {
					return err
				}
			}
			return r.MarkResolved(ctx, force, paths...)
		}
	}, func(err error) {
		for _, t := range mergeTabs {
			t.merge.saving = false
		}
		defer w.continueClose()
		if !w.git.isActiveRepoState(rs) {
			return
		}
		switch {
		case errors.Is(err, gitx.ErrMarkers) && !force:
			w.askForceConflict(func() {
				if w.git.repoIsCurrent(rs, gen) && head == rs.status.Head && op == rs.status.Operation {
					w.resolveGitConflicts(paths, mode, true)
				}
			})
		case err != nil:
			w.gitFailed(err, "resolve")
		default:
			for _, t := range mergeTabs {
				if !rs.byRel[t.merge.rel].Conflict && (mode != markConflictResolved || !t.dirty()) {
					w.dropTabs([]int{t.id})
				}
			}
			w.gitResolutionDone(before)
		}
	})
}

func verifyConflictMarkerEncodings(ctx context.Context, r *gitx.Repo, paths []string, fallback document.Encoding) error {
	for _, rel := range paths {
		v, err := r.ConflictVersions(ctx, rel)
		if err != nil {
			return err
		}
		raw := v.Worktree
		if !bytes.HasPrefix(raw, []byte("\xef\xbb\xbf")) &&
			!bytes.HasPrefix(raw, []byte("\xff\xfe")) && !bytes.HasPrefix(raw, []byte("\xfe\xff")) {
			continue
		}
		doc, err := document.Decode(rel, raw, document.LoadOptions{Fallback: fallback})
		if err != nil {
			return err
		}
		if doc.Kind == document.Text && gitConflictMarkers([]byte(doc.Text)) {
			return fmt.Errorf("%w: %q", gitx.ErrMarkers, rel)
		}
	}
	return nil
}

func (w *Workbench) askForceConflict(run func()) {
	w.ask = &askRequest{open: true, title: locales.GitConflictForceTitle(), body: locales.GitConflictForceHint(),
		confirm: locales.GitConflictMarkResolved(), danger: true, do: run}
}

func (w *Workbench) gitResolutionDone(before int) {
	rs := w.git.repoState
	if before > 0 && rs.conflicts == 0 {
		if rs.integrationBlocked() {
			gen, head, op := rs.gen, rs.status.Head, rs.status.Operation
			w.toastAction(locales.GitConflictsResolved(), locales.GitOpContinueNamed(operationName(rs.status.Operation.Kind)), func() {
				if w.git.repoIsCurrent(rs, gen) && head == rs.status.Head && op == rs.status.Operation && rs.conflicts == 0 {
					w.continueGitOperation()
				}
			})
		} else {
			w.toast(locales.GitConflictsResolved())
		}
	}
}

func (w *Workbench) gitConflictMenu(files []gitx.FileStatus) []menuEntry {
	var paths []string
	for _, f := range files {
		if f.Conflict {
			paths = append(paths, f.Path)
		}
	}
	if len(paths) == 0 {
		return nil
	}
	reason, busy := w.conflictMergeReason(paths), w.git.writeBlocked()
	return []menuEntry{
		{Icon: icons.Diff, Label: locales.GitConflictMerge(), Disabled: reason != "" || busy, InlineNote: reason,
			Do: func() { w.openMergeConflict(paths[0]) }},
		{Icon: icons.ArrowLeft, Label: locales.GitConflictAcceptOurs(), Disabled: busy, Do: func() { w.resolveGitConflicts(paths, resolveConflictOurs, false) }},
		{Icon: icons.ArrowRight, Label: locales.GitConflictAcceptTheirs(), Disabled: busy, Do: func() { w.resolveGitConflicts(paths, resolveConflictTheirs, false) }},
		{Icon: icons.Check, Label: locales.GitConflictMarkResolved(), Disabled: busy, Do: func() { w.resolveGitConflicts(paths, markConflictResolved, false) }},
		{Icon: icons.Warning, Label: locales.GitViewConflicts(), Do: func() { w.openGitConflicts(paths) }},
	}
}

func (w *Workbench) gitMarkerBanner(c *ui.Context, p *theme.Palette, t *docTab) {
	w.refreshGitMarkerCache(t)
	if !t.hasMarkers {
		return
	}
	rel, _ := w.git.relPath(t.path)
	f := w.git.byRel[rel]
	banner(c.Key("git-marker-banner"), p, icons.Warning, p.Warning, locales.GitConflictFileMarkers(), func() {
		if !f.Conflict {
			return
		}
		reason := w.conflictMergeReason([]string{rel})
		busy := w.git.writeBlocked()
		gitConflictMergeButton(c, p, "marker-open-merge", locales.GitConflictOpenMerge(), reason, buttonSmallPrimary, busy,
			func() { w.openMergeConflict(rel) })
		IconButton{Icon: icons.ArrowLeft, Label: locales.GitConflictAcceptOurs(), Disabled: busy}.Build(c.Key("marker-accept-ours")).
			OnClick(func() { w.resolveGitConflicts([]string{rel}, resolveConflictOurs, false) })
		IconButton{Icon: icons.ArrowRight, Label: locales.GitConflictAcceptTheirs(), Disabled: busy}.Build(c.Key("marker-accept-theirs")).
			OnClick(func() { w.resolveGitConflicts([]string{rel}, resolveConflictTheirs, false) })
	})
}

func (w *Workbench) refreshGitMarkerCache(t *docTab) {
	buf := t.st.Buffer
	if t.markerBuf == buf && t.markerVersion == buf.Version() {
		return
	}
	snapshot := buf.Snapshot()
	if t.markerBuf != buf {
		t.hasMarkers = false
	}
	t.markerBuf, t.markerVersion = buf, snapshot.Version()
	if snapshot.Len() <= noHighlightSize || w.win == nil {
		t.hasMarkers = gitConflictMarkersText(snapshot.String())
		return
	}
	go func() {
		markers := gitConflictMarkersText(snapshot.String())
		w.update(func() {
			if w.hasTab(t) && t.markerBuf == buf && t.markerVersion == snapshot.Version() {
				t.hasMarkers = markers
			}
		})
	}()
}

func gitConflictMarkers(text []byte) bool {
	return gitConflictMarkersText(string(bytes.TrimPrefix(text, []byte("\xef\xbb\xbf"))))
}

func gitConflictMarkersText(text string) bool {
	if !strings.Contains(text, "<<<<<<<") && !strings.Contains(text, "|||||||") && !strings.Contains(text, ">>>>>>>") {
		return false
	}
	for line := range strings.SplitSeq(text, "\n") {
		if len(line) < 7 || !strings.ContainsRune("<|>", rune(line[0])) {
			continue
		}
		rest := strings.TrimLeft(line, line[:1])
		if len(line)-len(rest) >= 7 && (rest == "" || strings.ContainsRune(" \t\r", rune(rest[0]))) {
			return true
		}
	}
	return false
}
