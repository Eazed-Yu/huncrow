package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/locales"
)

type gitMutation func(context.Context, *gitx.Repo) error

func (w *Workbench) startGitMutation(command string, integrate bool, run gitMutation, done func(error)) bool {
	return w.startGitMutationFor(w.git.repoState, command, integrate, run, done)
}

func (w *Workbench) startGitMutationFor(rs *repoState, command string, integrate bool, run gitMutation, done func(error)) bool {
	if rs == nil || rs.repo == nil || rs.writeBlocked() {
		return false
	}
	if integrate && rs.integrationBlocked() {
		if w.git.isActiveRepoState(rs) {
			w.toast(locales.GitOperationInProgress())
		}
		return false
	}
	rs.busy = true
	gen := rs.gen
	w.logf(outputGit, false, locales.OutputGitCommand(command))
	w.gitWriteStatusFor(rs, run, func(err error, status statusResult) {
		rs.busy = false
		rs.historyDirty.Store(true)
		w.applyStatus(rs, status)
		if rs.gen == gen && done != nil {
			done(err)
		}
	})
	return true
}

type gitRemoteMutation func(context.Context, *gitx.Repo, func(string)) error

func (w *Workbench) startGitRemote(kind remoteKind, command string, integrate bool, run gitRemoteMutation, done func(error)) bool {
	return w.startGitRemoteFor(w.git.repoState, kind, command, integrate, run, done)
}

func (w *Workbench) startGitRemoteFor(rs *repoState, kind remoteKind, command string, integrate bool, run gitRemoteMutation, done func(error)) bool {
	if rs == nil || rs.repo == nil {
		return false
	}
	ctx, cancel := context.WithCancel(rs.ctx)
	op := &remoteOp{kind: kind, cancel: cancel}
	gen := rs.gen
	var last time.Time
	progress := func(line string) {
		if time.Since(last) < progressInterval {
			return
		}
		last = time.Now()
		w.updateRepo(rs, gen, func() {
			if rs.remote == op {
				op.progress = line
			}
		})
	}
	if !w.startGitMutationFor(rs, command, integrate, func(_ context.Context, repo *gitx.Repo) error {
		return run(ctx, repo, progress)
	}, func(err error) {
		rs.remote = nil
		cancel()
		if done != nil {
			done(err)
		}
	}) {
		cancel()
		return false
	}
	rs.remote = op
	if w.git.isActiveRepoState(rs) {
		w.showView(viewGit)
	}
	return true
}

func (w *Workbench) gitIntegrationDone(err error, op, success string) {
	w.gitIntegrationDoneFor(w.git.repoState, err, op, success)
}

func (w *Workbench) gitIntegrationDoneFor(rs *repoState, err error, op, success string) {
	switch {
	case err == nil:
		w.toast(success)
	case errors.Is(err, gitx.ErrConflicts), errors.Is(err, gitx.ErrStashConflict):
		w.gitConflictToastFor(rs, locales.GitConflictNotice())
	default:
		w.gitFailed(err, op)
	}
}

func (w *Workbench) gitConflictToast(message string) {
	w.gitConflictToastFor(w.git.repoState, message)
}

func (w *Workbench) gitConflictToastFor(rs *repoState, message string) {
	if rs == nil {
		rs = w.git.repoState
	}
	gen := rs.gen
	w.toastAction(message, locales.GitViewConflicts(), func() {
		if w.git.repoValid(rs, gen) {
			w.openGitConflictsFor(rs, nil)
		}
	})
}

func (w *Workbench) offerGitTerminal(dir, line string) {
	w.offerGitTerminalFor(w.git.repoState, dir, line)
}

func (w *Workbench) offerGitTerminalFor(rs *repoState, dir, line string) {
	if rs == nil {
		rs = w.git.repoState
	}
	gen := rs.gen
	if strings.TrimSpace(line) == "" {
		w.toast(locales.GitAuthRequired())
		return
	}
	w.toastAction(locales.GitAuthRequired(), locales.GitRunInTerminal(), func() {
		if w.git.repoValid(rs, gen) {
			w.runInTerminal(dir, line)
		}
	})
}
