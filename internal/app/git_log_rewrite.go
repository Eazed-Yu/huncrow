package app

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type gitLogResetMode struct {
	id          string
	mode        gitx.ResetMode
	label, note func() string
}

var gitLogResetModes = []gitLogResetMode{
	{"soft", gitx.ResetSoft, locales.GitLogResetSoft, locales.GitLogResetSoftNote},
	{"mixed", gitx.ResetMixed, locales.GitLogResetMixed, locales.GitLogResetMixedNote},
	{"hard", gitx.ResetHard, locales.GitLogResetHard, locales.GitLogResetHardNote},
	{"keep", gitx.ResetKeep, locales.GitLogResetKeep, locales.GitLogResetKeepNote},
}

func (w *Workbench) openGitLogReset(cm gitx.LogCommit, head string) {
	mode := gitx.ResetMixed
	d := &formDialog{id: "reset-dialog", title: locales.GitLogResetTitle(), primary: locales.GitLogResetConfirm()}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		for _, choice := range gitLogResetModes {
			ui.Column(c.Key("reset-" + choice.id)).AlignItems(ui.Stretch).Children(func() {
				b := branchMenuButton(c.Key("mode"), p, menuEntry{Icon: icons.Commit, Label: choice.label(), Checked: mode == choice.mode, Danger: choice.mode == gitx.ResetHard})
				if choice.mode == gitx.ResetSoft && !d.danger {
					b.AutoFocus()
				}
				b.OnClick(func() { mode = choice.mode; d.danger = mode == gitx.ResetHard })
				ui.Text(c, choice.note()).FontSize(theme.FontCaption).TextColor(p.Text2).Padding(0, theme.Space8)
			})
		}
	}
	d.submit = func() {
		w.dismissForm(d)
		choice := mode
		w.confirmGitLogRewrite(head, func(ctx context.Context, repo *gitx.Repo) ([]string, error) {
			return gitLogResetAffected(ctx, repo, cm.Hash)
		}, func() {
			var undo gitx.Undo
			w.startGitLogRewrite("reset", head, func(ctx context.Context, repo *gitx.Repo) error {
				var err error
				undo, err = repo.Reset(ctx, cm.Hash, choice)
				return err
			}, func(err error) { w.gitLogResetDone(choice, undo, err) })
		})
	}
	w.showGitForm(d)
}

func gitLogResetAffected(ctx context.Context, repo *gitx.Repo, target string) ([]string, error) {
	steps, err := repo.RebasePlan(ctx, target)
	if errors.Is(err, gitx.ErrMergesInRange) {
		return nil, errors.New(locales.GitLogMergeRange())
	}
	if err != nil {
		return nil, err
	}
	affected := make([]string, len(steps))
	for i, step := range steps {
		affected[i] = step.Hash
	}
	return affected, nil
}

func (w *Workbench) gitLogResetDone(mode gitx.ResetMode, undo gitx.Undo, err error) {
	var changes *gitx.LocalChangesError
	switch {
	case mode == gitx.ResetKeep && errors.As(err, &changes):
		w.ask = &askRequest{open: true, title: locales.GitLogResetKeep(), body: gitLogResetKeepMessage(changes)}
	case err != nil:
		w.gitFailed(err, "reset")
		if !undo.Empty() {
			w.offerGitLogResetUndo(undo, locales.GitLogResetRecover())
		}
	case mode == gitx.ResetHard && !undo.Empty():
		w.offerGitLogResetUndo(undo, locales.GitLogResetDone())
	default:
		w.toast(locales.GitLogResetDone())
	}
}

func gitLogResetKeepMessage(err *gitx.LocalChangesError) string {
	return locales.GitLogResetKeepFiles(strings.Join(err.Files, "\n"))
}

func (w *Workbench) confirmGitLogRewrite(expectedHead string, affected func(context.Context, *gitx.Repo) ([]string, error), run func()) {
	g := &w.git
	rs := g.repoState
	repo, ctx, gen, head := rs.repo, rs.ctx, rs.gen, rs.status.Head
	if repo == nil || rs.writeBlocked() || rs.integrationBlocked() || rs.conflicts > 0 {
		return
	}
	if head != expectedHead {
		w.toast(locales.GitLogHeadChanged())
		return
	}
	g.log.rewriteGeneration++
	seq := g.log.rewriteGeneration
	go func() {
		actual, err := repo.ResolveRev(ctx, "HEAD")
		var hashes []string
		if err == nil && actual != expectedHead {
			err = errors.New(locales.GitLogHeadChanged())
		}
		if err == nil {
			hashes, err = affected(ctx, repo)
		}
		var pushed map[string]bool
		if err == nil && len(hashes) > 0 {
			pushed, err = repo.Pushed(ctx, hashes...)
		}
		w.updateCurrentRepo(rs, gen, func() {
			if g.log.rewriteGeneration != seq {
				return
			}
			if err != nil {
				w.gitFailed(err, "pushed")
				return
			}
			apply := func() {
				if !g.repoIsCurrent(rs, gen) {
					return
				}
				if rs.status.Head != head {
					w.toast(locales.GitLogHeadChanged())
					return
				}
				run()
			}
			w.confirmPushedGitLogRewrite(hashes, pushed, apply)
		})
	}()
}

func (w *Workbench) confirmPushedGitLogRewrite(hashes []string, pushed map[string]bool, apply func()) {
	for _, hash := range hashes {
		if pushed[hash] {
			w.ask = &askRequest{open: true, title: locales.GitLogRewriteWarning(), body: locales.GitLogRewritePushed(),
				confirm: locales.GitLogContinue(), danger: true, do: apply}
			return
		}
	}
	apply()
}

func (w *Workbench) confirmGitLogRange(check *gitCommitCheck, run func()) {
	hashes := gitCommitHashes(check.head, false)
	w.confirmGitLogRewrite(check.headHash, func(context.Context, *gitx.Repo) ([]string, error) { return hashes, nil }, run)
}

func (w *Workbench) rewordGitLogCommit(cm gitx.LogCommit, check *gitCommitCheck) {
	w.gitLogEditMessage(locales.GitLogRewordTitle(), gitCommitMessage(check.details[cm.Hash]), false, func(message string) {
		w.confirmGitLogRange(check, func() {
			w.startGitLogRewrite("reword", check.headHash, func(ctx context.Context, repo *gitx.Repo) error {
				return repo.Reword(ctx, cm.Hash, message)
			}, func(err error) { w.gitIntegrationDone(err, "reword", locales.GitLogRewriteDone()) })
		})
	}, nil)
}

func (w *Workbench) gitLogEditMessage(title, message string, optional bool, saved func(string), cancel func()) {
	d := &formDialog{id: "git-log-message-dialog", title: title, primary: locales.ActionSave(), noEnterSubmit: true, cancel: cancel}
	if !optional {
		d.rules = []formRule{requiredField(&message)}
	}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		ui.TextAreaBase(c.Key("git-log-commit-message"), &message).Height(theme.GitLogMetadataHeight).
			Padding(theme.Space8).Border(theme.Hairline, p.Line).Radius(theme.RadiusM).Background(p.Base).
			FontSize(theme.FontUI).TextColor(p.Text).Label(locales.GitCommitMessage()).AutoFocus().OnChange(func() { d.edit(&message) })
	}
	d.submit = func() { w.form = nil; saved(message) }
	w.showGitForm(d)
}

func (w *Workbench) askDropGitLogCommits(commits []gitx.LogCommit, check *gitCommitCheck) {
	hashes := gitCommitHashes(commits, false)
	w.ask = &askRequest{open: true, title: locales.GitLogDropTitle(), body: locales.GitLogDropWarning(len(hashes)),
		confirm: locales.GitLogDropTitle(), danger: true, do: func() {
			w.confirmGitLogRange(check, func() {
				w.startGitLogRewrite("drop", check.headHash, func(ctx context.Context, repo *gitx.Repo) error { return repo.Drop(ctx, hashes...) },
					func(err error) { w.gitIntegrationDone(err, "drop", locales.GitLogRewriteDone()) })
			})
		}}
}

func (w *Workbench) openGitLogCombine(commits []gitx.LogCommit, check *gitCommitCheck, squash bool) {
	target := check.head[len(check.head)-1]
	rev := target.Short
	title := locales.GitLogFixupTitle()
	if squash {
		title = locales.GitLogSquashTitle()
	}
	d := &formDialog{id: "git-log-combine", title: title, primary: locales.GitLogApply()}
	d.rules = []formRule{requiredField(&rev)}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		d.field(c, p, "git-log-combine-target", locales.GitLogCombineTargetField(), &rev, true, locales.GitLogCombineTargetHint())
		if rev == target.Short || rev == target.Hash {
			ui.Text(c, locales.GitLogCombineTarget(target.Short, target.Subject)).FontSize(theme.FontUI).TextColor(p.Text)
		}
	}
	d.submit = func() {
		if rev == target.Short || rev == target.Hash {
			w.dismissForm(d)
			w.combineGitLogCommits(commits, target, check, squash)
			return
		}
		w.loadGitLogCombineTarget(d, commits, check, &rev, squash)
	}
	w.showGitForm(d)
}

func (w *Workbench) loadGitLogCombineTarget(d *formDialog, commits []gitx.LogCommit, check *gitCommitCheck, requested *string, squash bool) {
	type checkedTarget struct {
		hash string
		info gitCommitCheck
	}
	d.disabled, d.err = true, ""
	rev := strings.TrimSpace(*requested)
	gitFormRead(w, d, func(repo *gitx.Repo, ctx context.Context) (checkedTarget, error) {
		hash, err := repo.ResolveRev(ctx, rev)
		if err != nil {
			return checkedTarget{}, err
		}
		hashes := gitCommitHashes(commits, false)
		if !slices.Contains(hashes, hash) {
			hashes = append(hashes, hash)
		}
		info := readGitCommitCheck(ctx, repo, hashes)
		info.headHash = check.headHash
		return checkedTarget{hash: hash, info: info}, info.err
	}, func(result checkedTarget, err error) {
		d.disabled = false
		if strings.TrimSpace(*requested) != rev {
			return
		}
		if err != nil {
			d.err = shortMessage(err)
			return
		}
		i, ok := result.info.onHead[result.hash]
		if !ok || i != len(result.info.head)-1 || result.info.mergeRange ||
			(squash && len(result.info.details[result.hash].Parents) == 0) {
			d.err = locales.GitLogCombineTargetInvalid()
			return
		}
		for _, cm := range commits {
			if _, ok := result.info.onHead[cm.Hash]; !ok {
				d.err = locales.GitLogCombineTargetInvalid()
				return
			}
		}
		w.dismissForm(d)
		w.combineGitLogCommits(commits, result.info.head[i], &result.info, squash)
	})
}

func (w *Workbench) combineGitLogCommits(commits []gitx.LogCommit, target gitx.LogCommit, check *gitCommitCheck, squash bool) {
	chosen := gitCommitHashes(commits, false)
	chosen = slices.DeleteFunc(chosen, func(hash string) bool { return hash == target.Hash })
	if squash {
		w.squashGitLogCommits(target, chosen, check)
		return
	}
	w.confirmGitLogRange(check, func() {
		w.startGitLogRewrite("fixup", check.headHash, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.Fixup(ctx, target.Hash, chosen...)
		}, func(err error) { w.gitIntegrationDone(err, "fixup", locales.GitLogRewriteDone()) })
	})
}

func (w *Workbench) squashGitLogCommits(target gitx.LogCommit, chosen []string, check *gitCommitCheck) {
	base := check.details[target.Hash].Parents[0]
	messages := []string{gitCommitMessage(check.details[target.Hash])}
	for _, cm := range slices.Backward(check.head) {
		if slices.Contains(chosen, cm.Hash) {
			messages = append(messages, gitCommitMessage(check.details[cm.Hash]))
		}
	}
	w.gitLogEditMessage(locales.GitLogSquashTitle(), strings.Join(messages, "\n\n"), false, func(message string) {
		w.confirmGitLogRange(check, func() {
			w.startGitLogRewrite("squash", check.headHash, func(ctx context.Context, repo *gitx.Repo) error {
				plan, err := repo.RebasePlan(ctx, base)
				if err != nil {
					return err
				}
				steps, err := gitLogSquashSteps(plan, target.Hash, chosen, message)
				if err != nil {
					return err
				}
				return repo.InteractiveRebase(ctx, base, steps)
			}, func(err error) { w.gitIntegrationDone(err, "squash", locales.GitLogRewriteDone()) })
		})
	}, nil)
}

func gitLogSquashSteps(plan []gitx.RebaseStep, target string, commits []string, message string) ([]gitx.RebaseStep, error) {
	at := slices.IndexFunc(plan, func(step gitx.RebaseStep) bool { return step.Hash == target })
	if at < 0 || len(commits) == 0 {
		return nil, errors.New(locales.GitLogHeadChanged())
	}
	var fold, rest []gitx.RebaseStep
	for _, step := range plan[at+1:] {
		if slices.Contains(commits, step.Hash) {
			step.Action = gitx.RebaseSquash
			fold = append(fold, step)
		} else {
			rest = append(rest, step)
		}
	}
	if len(fold) != len(commits) {
		return nil, errors.New(locales.GitLogHeadChanged())
	}
	fold[len(fold)-1].Message = message
	return slices.Concat(plan[:at+1], fold, rest), nil
}

func (w *Workbench) offerGitLogResetUndo(undo gitx.Undo, message string) {
	rs := w.git.repoState
	gen := rs.gen
	w.toastAction(message, locales.ActionUndo(), func() {
		if w.git.repoIsCurrent(rs, gen) {
			w.restoreFor(rs, undo)
		}
	})
}

func (w *Workbench) startGitLogRewrite(command, head string, run gitMutation, done func(error)) bool {
	rs := w.git.repoState
	return w.startGitLogMutationFor(rs, command, func(ctx context.Context, repo *gitx.Repo) error {
		actual, err := repo.ResolveRev(ctx, "HEAD")
		if err != nil {
			return err
		}
		if head != actual {
			return errors.New(locales.GitLogHeadChanged())
		}
		return run(ctx, repo)
	}, func(err error) {
		if w.git.isActiveRepoState(rs) && done != nil {
			done(err)
		}
	})
}
