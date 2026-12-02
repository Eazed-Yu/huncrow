package app

import (
	"context"
	"errors"
	"strconv"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

const gitUpdateCountLimit = 1000

type gitUpdatePreferences struct {
	method          string
	autoStash, skip bool
}

func (p gitUpdatePreferences) options() gitx.UpdateOptions {
	o := gitx.UpdateOptions{AutoStash: p.method == "" || p.autoStash}
	switch p.method {
	case "rebase":
		o.Method = gitx.UpdateRebase
	case "fastForward":
		o.Method = gitx.UpdateFastForward
	default:
		o.Method = gitx.UpdateMerge
	}
	return o
}

func updateMethodName(method gitx.UpdateMethod) string {
	switch method {
	case gitx.UpdateRebase:
		return "rebase"
	case gitx.UpdateFastForward:
		return "fastForward"
	default:
		return "merge"
	}
}

func (w *Workbench) updateGit(forceOptions bool) {
	if w.git.repo == nil || w.git.writeBlocked() || w.git.integrationBlocked() {
		return
	}
	if w.git.updatePrefs.skip && !forceOptions {
		w.runGitUpdate(w.git.updatePrefs.options(), nil)
		return
	}
	w.openUpdateForm(nil)
}

func (w *Workbench) openUpdateForm(then func(bool)) {
	options := w.git.updatePrefs.options()
	method, auto, skip := int(options.Method), options.AutoStash, w.git.updatePrefs.skip
	d := &formDialog{id: "update-dialog", title: locales.GitUpdateTitle(), primary: locales.GitUpdateAction()}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		Pills(c.Key("update-method"), locales.GitUpdateMethodLabel(), &method, []Pill{
			{Text: locales.GitUpdateMerge()},
			{Text: locales.GitUpdateRebase()},
			{Text: locales.GitUpdateFF()},
		}).AutoFocus().OnShortcut(0, ui.KeyEnter, d.trySubmit)
		d.check(c.Key("update-auto-stash"), p, locales.GitUpdateAutoStash(), &auto, false)
		d.check(c.Key("update-skip-dialog"), p, locales.GitUpdateSkipDialog(), &skip, false)
	}
	if then != nil {
		d.cancel = func() { then(false) }
	}
	d.submit = func() {
		selected := gitx.UpdateMethod(method)
		w.git.updatePrefs = gitUpdatePreferences{method: updateMethodName(selected), autoStash: auto, skip: skip}
		w.form = nil
		w.runGitUpdate(gitx.UpdateOptions{Method: selected, AutoStash: auto}, then)
	}
	w.showGitForm(d)
}

type updateOutcome struct {
	result   gitx.UpdateResult
	count    int
	countErr error
	authLine string
}

func (w *Workbench) runGitUpdate(o gitx.UpdateOptions, then func(bool)) {
	g := &w.git
	if g.repo == nil || g.writeBlocked() || g.integrationBlocked() {
		finishUpdate(then, false)
		return
	}
	if g.status.Upstream == "" {
		w.updateNoUpstream(o, then)
		return
	}
	var out updateOutcome
	root, shell, upstream := g.repo.Root(), w.goos, g.status.Upstream
	w.startGitRemote(remoteUpdate, "update", true, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		var err error
		out.result, err = repo.Update(ctx, o, progress)
		if errors.Is(err, gitx.ErrAuthRequired) {
			if remotes, readErr := repo.Remotes(ctx); readErr == nil {
				remote, _ := splitRemoteBranch(upstream, remotes)
				out.authLine = shellLine(repo.CommandLine("fetch", gitx.RemoteOptions{Remote: remote}), shell)
			}
		}
		if err == nil && out.result.Before != out.result.After {
			var compared gitx.BranchComparison
			compared, out.countErr = repo.CompareRefs(ctx, out.result.Before, out.result.After, gitUpdateCountLimit+1)
			out.count = len(compared.OnlyB)
		}
		return err
	}, func(err error) {
		if errors.Is(err, gitx.ErrAuthRequired) {
			w.offerGitTerminal(root, out.authLine)
			finishUpdate(then, false)
			return
		}
		w.finishGitUpdate(o, out, err, then)
	})
}

func finishUpdate(then func(bool), success bool) {
	if then != nil {
		then(success)
	}
}

type updateFailureKind int

const (
	updateFailed updateFailureKind = iota
	updateMissingUpstream
	updateCannotFF
	updateLocalChanges
	updateConflicted
)

func classifyUpdateError(err error, upstream string) updateFailureKind {
	switch {
	case errors.Is(err, gitx.ErrConflicts), errors.Is(err, gitx.ErrStashConflict):
		return updateConflicted
	case errors.Is(err, gitx.ErrNotFastForward):
		return updateCannotFF
	case errors.Is(err, gitx.ErrLocalChanges):
		return updateLocalChanges
	case upstream == "" && !errors.Is(err, context.Canceled):
		return updateMissingUpstream
	default:
		return updateFailed
	}
}

func (w *Workbench) finishGitUpdate(o gitx.UpdateOptions, out updateOutcome, err error, then func(bool)) {
	if err == nil {
		w.toastGitUpdate(out)
		finishUpdate(then, true)
		return
	}
	switch classifyUpdateError(err, w.git.status.Upstream) {
	case updateMissingUpstream:
		w.updateNoUpstream(o, then)
	case updateCannotFF:
		w.confirmUpdateMethod(o, then)
	case updateLocalChanges:
		if o.AutoStash {
			w.gitFailed(err, "update")
			finishUpdate(then, false)
			return
		}
		w.confirmUpdateAutoStash(o, then)
	case updateConflicted:
		w.gitConflictToast(locales.GitConflictNotice())
		finishUpdate(then, false)
	default:
		w.gitFailed(err, "update")
		finishUpdate(then, false)
	}
}

func (w *Workbench) updateNoUpstream(o gitx.UpdateOptions, then func(bool)) {
	st, gen := w.git.status, w.git.gen
	if st.Detached || st.Branch == "" {
		w.toast(locales.GitUpdateNoUpstream())
		finishUpdate(then, false)
		return
	}
	w.toastAction(locales.GitUpdateNoUpstream(), locales.GitBranchUpstream(), func() {
		if gen != w.git.gen || w.git.status.Branch != st.Branch {
			return
		}
		w.openUpstreamForm(st.Branch, "", func() { w.runGitUpdate(o, then) })
	})
	finishUpdate(then, false)
}

func (w *Workbench) confirmUpdateMethod(o gitx.UpdateOptions, then func(bool)) {
	d := &formDialog{id: "update-fast-forward-dialog", title: locales.GitUpdateCannotFF()}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		ui.Row(c).Gap(theme.Space8).Children(func() {
			for _, item := range []struct {
				method gitx.UpdateMethod
				label  string
			}{{gitx.UpdateMerge, locales.GitUpdateMerge()}, {gitx.UpdateRebase, locales.GitUpdateRebase()}} {
				textButton(c.Key(item.method), p, item.label, buttonPrimary).OnClick(func() {
					w.form = nil
					o.Method = item.method
					w.runGitUpdate(o, then)
				})
			}
		})
	}
	d.cancel = func() { finishUpdate(then, false) }
	w.showGitForm(d)
}

func (w *Workbench) confirmUpdateAutoStash(o gitx.UpdateOptions, then func(bool)) {
	d := &formDialog{id: "update-auto-stash-dialog", title: locales.GitUpdateLocalChanges(), primary: locales.GitUpdateStashRetry(),
		body: func(*ui.Context, *theme.Palette, *formDialog) {}}
	d.submit = func() {
		w.form = nil
		o.AutoStash = true
		w.runGitUpdate(o, then)
	}
	d.cancel = func() { finishUpdate(then, false) }
	w.showGitForm(d)
}

func updateToastMessage(result gitx.UpdateResult, count int) string {
	if result.Before == result.After {
		return locales.GitUpdateCurrent()
	}
	n := strconv.Itoa(min(count, gitUpdateCountLimit))
	if count > gitUpdateCountLimit {
		n += "+"
	}
	return locales.GitUpdateCount(n)
}

func (w *Workbench) toastGitUpdate(out updateOutcome) {
	result := out.result
	if result.Before == result.After {
		w.toast(updateToastMessage(result, out.count))
		return
	}
	message := updateToastMessage(result, out.count)
	if out.countErr != nil {
		w.gitFailed(out.countErr, "compare")
		message = locales.GitUpdateAction()
	}
	gen := w.git.gen
	w.toastAction(message, locales.GitUpdateView(), func() {
		if gen == w.git.gen {
			w.openGitComparison(result.Before, result.After, result.Before[:min(7, len(result.Before))], result.After[:min(7, len(result.After))])
		}
	})
}
