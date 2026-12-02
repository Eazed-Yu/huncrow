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

func (w *Workbench) openTagForm(rev string) {
	if rev == "" {
		w.openTagFormWith(w.defaultGitRepo(), "", true)
		return
	}
	w.openTagFormWith(w.git.repoState, rev, false)
}

func (w *Workbench) openTagFormFor(rs *repoState, rev string) {
	w.openTagFormWith(rs, rev, false)
}

func (w *Workbench) openTagFormWith(rs *repoState, rev string, allowRepoSwitch bool) {
	if rs == nil {
		rs = w.git.repoState
	}
	var n refFormName
	message := ""
	d := &formDialog{
		id:             "new-tag-dialog",
		title:          locales.GitTagNewTitle(),
		primary:        locales.GitCreateRef(),
		disabled:       true,
		repoSelectable: allowRepoSwitch,
	}
	d.rules = []formRule{{&n.value, n.validation}}
	d.onRepoSwitch = func(_ *repoState) {
		n.checked, n.err = "", ""
		d.err, d.disabled = "", true
		if strings.TrimSpace(n.value) != "" {
			n.check(w, d, "", true)
		}
	}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		w.gitFormRepoField(c, p, d)
		d.field(c, p, "tag-name", locales.GitTagName(), &n.value, true)
		n.check(w, d, "", true)
		d.field(c, p, "tag-message", locales.GitTagMessage(), &message, false)
	}
	d.submit = func() {
		name, msg := strings.TrimSpace(n.value), strings.TrimSpace(message)
		w.submitGitForm(d, "tag", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.CreateTag(ctx, name, rev, msg)
		}, func() { w.toast(locales.GitTagCreated(name)) })
	}
	w.showGitFormFor(rs, d)
}

func (w *Workbench) openTagPush(tag string) {
	w.openTagPushFor(w.git.repoState, tag)
}

func (w *Workbench) openTagPushFor(rs *repoState, tag string) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil || rs.repo == nil || rs.writeBlocked() || rs.integrationBlocked() {
		return
	}
	d := &formDialog{id: "push-tag-dialog", title: locales.GitTagChooseRemote(), primary: locales.GitTagPush(), disabled: true}
	remote := ""
	var names []string
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		selectControl(c.Key("push-tag-remote"), p, locales.GitRemoteLabel(), &remote, names, func(v string) string { return v },
			d.disabled || d.running)
	}
	d.submit = func() {
		w.form = nil
		w.pushGitTagFor(rs, tag, remote)
	}
	w.showGitFormFor(rs, d)
	gitFormRead(w, d, (*gitx.Repo).Remotes, func(remotes []gitx.Remote, err error) {
		if err != nil {
			d.err = gitMessage(err)
			return
		}
		if len(remotes) == 1 {
			w.form = nil
			w.pushGitTagFor(rs, tag, remotes[0].Name)
			return
		}
		if len(remotes) == 0 {
			d.err = locales.GitNoRemotes()
			return
		}
		for _, r := range remotes {
			names = append(names, r.Name)
		}
		remote, d.disabled = names[0], false
	})
}

func (w *Workbench) pushGitTag(tag, remote string) {
	w.pushGitTagFor(w.git.repoState, tag, remote)
}

func (w *Workbench) pushGitTagFor(rs *repoState, tag, remote string) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil || rs.repo == nil {
		return
	}
	gen, root := rs.gen, rs.repo.Root()
	ref := "refs/tags/" + tag
	line := shellLine([]string{"git", "push", "--no-follow-tags", "--", remote, ref + ":" + ref}, w.goos)
	w.startGitRemoteFor(rs, remotePush, "push tag", true, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		return repo.PushTag(ctx, remote, tag, progress)
	}, func(err error) {
		if !w.git.repoValid(rs, gen) {
			return
		}
		if errors.Is(err, gitx.ErrAuthRequired) {
			w.offerGitTerminalFor(rs, root, line)
			return
		}
		w.gitIntegrationDoneFor(rs, err, "push tag", locales.GitTagPushed(tag))
	})
}

func (w *Workbench) askDeleteTag(tag string) {
	w.askDeleteTagFor(w.git.repoState, tag)
}

func (w *Workbench) askDeleteTagFor(rs *repoState, tag string) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil {
		return
	}
	gen := rs.gen
	w.ask = &askRequest{title: locales.GitTagDeleteAsk(tag), confirm: locales.ActionDelete(), danger: true, open: true, do: func() {
		if !w.git.repoValid(rs, gen) {
			return
		}
		w.startGitMutationFor(rs, "tag -d", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.DeleteTag(ctx, tag)
		}, func(err error) {
			if w.git.repoValid(rs, gen) {
				w.gitIntegrationDoneFor(rs, err, "tag -d", locales.GitTagDeleted(tag))
			}
		})
	}}
}

func (w *Workbench) askDeleteBranch(it branchItem) {
	w.askDeleteBranchFor(w.git.repoState, it)
}

func (w *Workbench) askDeleteBranchFor(rs *repoState, it branchItem) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil {
		return
	}
	title, body := locales.GitBranchDeleteAsk(it.name()), ""
	if it.branch.Remote {
		title, body = locales.GitBranchRemoteDeleteAsk(it.name()), locales.GitBranchRemoteDeleteBody()
	}
	gen := rs.gen
	confirm := func() {
		if !w.git.repoValid(rs, gen) || rs.repo == nil {
			return
		}
		if it.branch.Remote {
			w.deleteRemoteBranchFor(rs, it)
			return
		}
		w.deleteLocalBranchFor(rs, it.branch, false)
	}
	w.ask = &askRequest{title: title, body: body, confirm: locales.ActionDelete(), danger: true, open: true, do: confirm}
}

func (w *Workbench) deleteLocalBranch(branch gitx.Branch, force bool) {
	w.deleteLocalBranchFor(w.git.repoState, branch, force)
}

func (w *Workbench) deleteLocalBranchFor(rs *repoState, branch gitx.Branch, force bool) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil {
		return
	}
	gen := rs.gen
	var commit string
	w.startGitMutationFor(rs, "branch delete", false, func(ctx context.Context, repo *gitx.Repo) error {
		branches, err := repo.Branches(ctx)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(branches, func(br gitx.Branch) bool { return !br.Remote && br.Name == branch.Name })
		if i >= 0 {
			commit = branches[i].Commit
		}
		return repo.DeleteBranch(ctx, branch.Name, force)
	}, func(err error) {
		if !w.git.repoValid(rs, gen) {
			return
		}
		switch {
		case errors.Is(err, gitx.ErrNotMerged) && !force:
			w.ask = &askRequest{title: locales.GitBranchNotMerged(branch.Name), confirm: locales.ActionDelete(), danger: true,
				open: true, do: func() {
					if w.git.repoValid(rs, gen) {
						w.deleteLocalBranchFor(rs, branch, true)
					}
				}}
		case err != nil:
			w.gitFailed(err, "branch delete")
		case commit == "":
			w.toast(locales.GitBranchDeleted(branch.Name))
		default:
			w.toastAction(locales.GitBranchDeleted(branch.Name), locales.GitBranchRestore(), func() {
				if w.git.repoValid(rs, gen) {
					w.restoreGitBranchFor(rs, branch.Name, commit)
				}
			})
		}
	})
}

func (w *Workbench) restoreGitBranch(name, commit string) {
	w.restoreGitBranchFor(w.git.repoState, name, commit)
}

func (w *Workbench) restoreGitBranchFor(rs *repoState, name, commit string) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil {
		return
	}
	gen := rs.gen
	w.startGitMutationFor(rs, "branch restore", false, func(ctx context.Context, repo *gitx.Repo) error {
		return repo.CreateBranch(ctx, name, commit, false)
	}, func(err error) {
		if w.git.repoValid(rs, gen) {
			w.gitIntegrationDoneFor(rs, err, "branch restore", locales.GitBranchRestored(name))
		}
	})
}

func (w *Workbench) deleteRemoteBranch(it branchItem) {
	w.deleteRemoteBranchFor(w.git.repoState, it)
}

func (w *Workbench) deleteRemoteBranchFor(rs *repoState, it branchItem) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil || rs.repo == nil {
		return
	}
	gen, root := rs.gen, rs.repo.Root()
	name := strings.TrimPrefix(it.branch.Name, it.remote+"/")
	ref := "refs/heads/" + name
	line := shellLine([]string{"git", "push", "--no-follow-tags", "--delete", "--", it.remote, ref}, w.goos)
	w.startGitRemoteFor(rs, remotePush, "push --delete", false, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		return repo.DeleteRemoteBranch(ctx, it.remote, name, progress)
	}, func(err error) {
		if !w.git.repoValid(rs, gen) {
			return
		}
		if errors.Is(err, gitx.ErrAuthRequired) {
			w.offerGitTerminalFor(rs, root, line)
			return
		}
		w.gitIntegrationDoneFor(rs, err, "push --delete", locales.GitBranchDeleted(it.name()))
	})
}

func (w *Workbench) commitRefMenuEntries(cm gitx.LogCommit) []menuEntry {
	rs := w.gitLogSingleRepo()
	if rs == nil {
		rs = w.git.repoState
	}
	return w.commitRefMenuEntriesFor(rs, cm)
}

func (w *Workbench) commitRefMenuEntriesFor(rs *repoState, cm gitx.LogCommit) []menuEntry {
	busy, blocked := rs == nil || rs.writeBlocked(), rs == nil || rs.integrationBlocked()
	note := ""
	if blocked {
		note = locales.GitOperationInProgress()
	}
	entries := []menuEntry{
		{Sep: true},
		{Icon: icons.Pin, Label: locales.GitTagNew(), Disabled: busy, Do: func() { w.openTagFormFor(rs, cm.Hash) }},
		{Icon: icons.NewBranch, Label: locales.GitBranchFrom(), Disabled: busy, Do: func() { w.openBranchFormFor(rs, cm.Hash, "") }},
		{Icon: icons.Commit, Label: locales.GitCheckoutCommit(), Disabled: busy || blocked, Note: note, Do: func() { w.confirmRevisionFor(rs, cm.Hash, cm.Short) }},
		{Icon: icons.Push, Label: locales.GitPushHere(), Disabled: busy || blocked, Note: note, Do: func() { w.openPushFormFor(rs, cm.Hash, true) }},
	}
	var tags []string
	for _, ref := range cm.Refs {
		if ref.Kind == gitx.RefTag {
			tags = append(tags, ref.Name)
		}
	}
	for _, tag := range tags {
		actions := []menuEntry{
			{Icon: icons.Push, Label: locales.GitTagPush(), Disabled: busy || blocked, Note: note, Do: func() { w.openTagPushFor(rs, tag) }},
			{Icon: icons.Delete, Label: locales.GitTagDelete(), Danger: true, Disabled: busy, Do: func() { w.askDeleteTagFor(rs, tag) }},
		}
		if len(tags) == 1 {
			entries = append(entries, actions...)
		} else {
			entries = append(entries, menuEntry{Icon: icons.Pin, Label: tag, Sub: actions})
		}
	}
	return entries
}
