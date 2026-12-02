package app

import (
	"context"
	"errors"
	"path"
	"strings"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/locales"
)

type gitMutation func(context.Context, *gitx.Repo) error

func (g *gitState) writeBlocked() bool {
	return g.busy || g.remote != nil || len(g.pending) != 0
}

func (g *gitState) integrationBlocked() bool {
	return g.status.Operation.Kind != gitx.OpNone
}

func (w *Workbench) startGitMutation(command string, integrate bool, run gitMutation, done func(error)) bool {
	g := &w.git
	if g.repo == nil || g.writeBlocked() {
		return false
	}
	if integrate && g.integrationBlocked() {
		w.toast(locales.GitOperationInProgress())
		return false
	}
	g.busy = true
	w.logf(outputGit, false, locales.OutputGitCommand(command))
	w.gitWriteStatus(run, func(err error, status statusResult) {
		g.busy = false
		g.historyDirty.Store(true)
		gen := g.gen
		w.applyStatus(status)
		if gen == g.gen {
			done(err)
		}
	})
	return true
}

type gitRemoteMutation func(context.Context, *gitx.Repo, func(string)) error

func (w *Workbench) startGitRemote(kind remoteKind, command string, integrate bool, run gitRemoteMutation, done func(error)) bool {
	if w.git.repo == nil {
		return false
	}
	ctx, cancel := context.WithCancel(w.git.ctx)
	op := &remoteOp{kind: kind, cancel: cancel}
	var last time.Time
	progress := func(line string) {
		if time.Since(last) < progressInterval {
			return
		}
		last = time.Now()
		w.update(func() {
			if w.git.remote == op {
				op.progress = line
			}
		})
	}
	if !w.startGitMutation(command, integrate, func(_ context.Context, repo *gitx.Repo) error {
		return run(ctx, repo, progress)
	}, func(err error) {
		w.git.remote = nil
		cancel()
		done(err)
	}) {
		cancel()
		return false
	}
	w.git.remote = op
	w.showView(viewGit)
	return true
}

func (w *Workbench) gitIntegrationDone(err error, op, success string) {
	switch {
	case err == nil:
		w.toast(success)
	case errors.Is(err, gitx.ErrConflicts), errors.Is(err, gitx.ErrStashConflict):
		w.gitConflictToast(locales.GitConflictNotice())
	default:
		w.gitFailed(err, op)
	}
}

func (w *Workbench) gitConflictToast(message string) {
	gen := w.git.gen
	w.toastAction(message, locales.GitViewConflicts(), func() {
		if gen == w.git.gen {
			w.focusFirstGitConflict()
		}
	})
}

func (w *Workbench) focusFirstGitConflict() {
	w.showView(viewGit)
	g := &w.git
	g.conflictCollapsed = false
	if len(g.conflictFiles) == 0 {
		return
	}
	file := g.conflictFiles[0].Path
	for dir := path.Dir(file); dir != "."; dir = path.Dir(dir) {
		delete(g.changesCollapsed, dir)
	}
	g.rebuildChangeRows()
	g.changesSelection.choose([]string{file}, 0, false, false)
	for i, row := range g.changesRows[0] {
		if !row.directory() && row.path == file {
			g.conflictList.ScrollIntoView(i)
			g.conflictList.Handle.Focus()
			break
		}
	}
}

func (w *Workbench) offerGitTerminal(dir, line string) {
	gen := w.git.gen
	if strings.TrimSpace(line) == "" {
		w.toast(locales.GitAuthRequired())
		return
	}
	w.toastAction(locales.GitAuthRequired(), locales.GitRunInTerminal(), func() {
		if gen == w.git.gen {
			w.runInTerminal(dir, line)
		}
	})
}
