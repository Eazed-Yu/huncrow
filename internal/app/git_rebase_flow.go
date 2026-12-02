package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
	"github.com/egoist/mygo/ui"
)

func (w *Workbench) openGitRebaseEditor(cm gitx.LogCommit, check *gitCommitCheck) {
	g := &w.git
	rs := g.repoState
	repo, gen, head := rs.repo, rs.gen, check.headHash
	if repo == nil {
		return
	}
	base := check.details[cm.Hash].Parents[0]
	d := &formDialog{id: "rebase-editor", title: locales.GitLogRebaseTitle(), primary: locales.GitLogRebaseStart(),
		wide: true, noEnterSubmit: true, disabled: true, submitKey: "rebase-start"}
	e := &gitRebaseEditor{base: base, head: head, dialog: d, details: make(map[string]gitx.LogCommit)}
	for _, entry := range check.head {
		e.details[entry.Hash] = entry
	}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) { w.gitRebaseBody(c, p, e) }
	d.cancel = func() {
		if g.log.rebase == e {
			g.log.rebase = nil
		}
	}
	d.submit = func() { w.confirmGitRebaseEditor(e) }
	g.log.rebase = e
	w.showGitForm(d)
	gitFormRead(w, d, func(repo *gitx.Repo, ctx context.Context) ([]gitx.RebaseStep, error) {
		return repo.RebasePlan(ctx, base)
	},
		func(plan []gitx.RebaseStep, err error) {
			if !g.repoIsCurrent(rs, gen) || w.form != d {
				return
			}
			if err != nil {
				if errors.Is(err, gitx.ErrMergesInRange) {
					d.err = locales.GitLogMergeRange()
				} else {
					d.err = shortMessage(err)
				}
				return
			}
			e.original, e.steps = plan, slices.Clone(plan)
			*keyboardRows(&e.list) = 0
			d.disabled = len(plan) == 0
		})
}

func (w *Workbench) editGitRebaseMessage(e *gitRebaseEditor, i int) {
	if !e.canEdit(i) {
		return
	}
	step := e.steps[i]
	title := locales.GitLogRewordTitle()
	message := step.Message
	squash := step.Action == gitx.RebaseSquash
	if squash {
		title = locales.GitLogSquashTitle()
	}
	restore := func() { w.showGitForm(e.dialog) }
	if !squash && message == "" {
		info := e.details[step.Hash]
		rs := e.dialog.repo
		if rs == nil {
			rs = w.git.repoState
		}
		repo, ctx, gen := rs.repo, rs.ctx, rs.gen
		if repo == nil {
			return
		}
		e.dialog.generation++
		seq := e.dialog.generation
		go func() {
			d, err := repo.CommitDetails(ctx, info.Hash)
			w.updateCurrentRepo(rs, gen, func() {
				if w.form != e.dialog || e.dialog.generation != seq {
					return
				}
				if err != nil {
					w.gitFailed(err, "show")
					return
				}
				w.gitLogEditMessage(title, gitCommitMessage(d), false, func(message string) { e.saveMessage(step.Hash, message); restore() }, restore)
			})
		}()
		return
	}
	w.gitLogEditMessage(title, message, squash, func(message string) { e.saveMessage(step.Hash, message); restore() }, restore)
}

func (w *Workbench) confirmGitRebaseEditor(e *gitRebaseEditor) {
	if message := e.validation(); message != "" {
		e.dialog.err = message
		return
	}
	if w.git.status.Head != e.head {
		e.dialog.err = locales.GitLogHeadChanged()
		return
	}
	hashes := make([]string, len(e.steps))
	for i, step := range e.steps {
		hashes[i] = step.Hash
	}
	apply := func() {
		w.confirmGitLogRewrite(e.head, func(context.Context, *gitx.Repo) ([]string, error) { return hashes, nil }, func() { w.runGitRebaseEditor(e) })
	}
	if e.allDropped() {
		w.ask = &askRequest{open: true, title: locales.GitLogRebaseTitle(), body: locales.GitLogRebaseAllDropped(), confirm: locales.GitLogRebaseStart(), danger: true, do: apply}
		return
	}
	apply()
}

func (w *Workbench) runGitRebaseEditor(e *gitRebaseEditor) {
	if len(w.git.status.Files) == 0 {
		w.startGitRebaseEditor(e, false)
		return
	}
	w.ask = &askRequest{open: true, title: locales.GitLogRebaseTitle(), body: locales.GitLogRebaseDirty(),
		confirm: locales.GitLogRebaseStash(), do: func() { w.startGitRebaseEditor(e, true) }}
}

func (w *Workbench) startGitRebaseEditor(e *gitRebaseEditor, stash bool) {
	rs := w.git.repoState
	steps := slices.Clone(e.steps)
	stashed := false
	if !w.startGitLogMutationFor(rs, "rebase", func(ctx context.Context, repo *gitx.Repo) error {
		head, err := repo.ResolveRev(ctx, "HEAD")
		if err != nil {
			return err
		}
		if head != e.head {
			return errors.New(locales.GitLogHeadChanged())
		}
		status, err := repo.Status(ctx)
		if err != nil {
			return err
		}
		if len(status.Files) > 0 {
			if !stash {
				return errors.New(locales.GitLogRebaseDirty())
			}
			if err := repo.StashPush(ctx, gitx.StashOptions{IncludeUntracked: true, Message: locales.GitLogRebaseStashMessage()}); err != nil {
				return err
			}
			stashed = true
		}
		return repo.InteractiveRebase(ctx, e.base, steps)
	}, func(err error) {
		if !w.git.isActiveRepoState(rs) {
			return
		}
		if stashed {
			w.git.log.rebaseStashed = true
		}
		if errors.Is(err, gitx.ErrRebaseStopped) {
			label := strings.TrimSpace(rs.status.Operation.Subject)
			if label == "" {
				label = gitLogShort(rs.status.Head)
			}
			w.toast(locales.GitLogRebaseStopped(label))
		} else {
			w.gitIntegrationDone(err, "rebase", locales.GitRebaseDone())
		}
		w.gitRebaseStashReminder()
	}) {
		return
	}
	w.dismissForm(e.dialog)
}

func (w *Workbench) gitRebaseStashReminder() {
	if !w.git.log.rebaseStashed || w.git.integrationBlocked() {
		return
	}
	w.git.log.rebaseStashed = false
	w.toastAction(locales.GitLogRebaseRestore(), locales.GitStashSection(), w.focusGitStash)
}
