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
	var n refFormName
	message := ""
	d := &formDialog{id: "new-tag-dialog", title: locales.GitTagNewTitle(), primary: locales.GitCreateRef(), disabled: true}
	d.rules = []formRule{{&n.value, n.validation}}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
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
	w.showGitForm(d)
}

func (w *Workbench) openTagPush(tag string) {
	if w.git.repo == nil || w.git.writeBlocked() || w.git.integrationBlocked() {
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
		w.pushGitTag(tag, remote)
	}
	w.showGitForm(d)
	gitFormRead(w, d, (*gitx.Repo).Remotes, func(remotes []gitx.Remote, err error) {
		if err != nil {
			d.err = gitMessage(err)
			return
		}
		if len(remotes) == 1 {
			w.form = nil
			w.pushGitTag(tag, remotes[0].Name)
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
	rs := w.git.repoState
	if rs.repo == nil {
		return
	}
	root := rs.repo.Root()
	ref := "refs/tags/" + tag
	line := shellLine([]string{"git", "push", "--no-follow-tags", "--", remote, ref + ":" + ref}, w.goos)
	w.startGitRemoteFor(rs, remotePush, "push tag", true, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		return repo.PushTag(ctx, remote, tag, progress)
	}, func(err error) {
		if !w.git.isActiveRepoState(rs) {
			return
		}
		if errors.Is(err, gitx.ErrAuthRequired) {
			w.offerGitTerminal(root, line)
			return
		}
		w.gitIntegrationDone(err, "push tag", locales.GitTagPushed(tag))
	})
}

func (w *Workbench) askDeleteTag(tag string) {
	rs := w.git.repoState
	gen := rs.gen
	w.ask = &askRequest{title: locales.GitTagDeleteAsk(tag), confirm: locales.ActionDelete(), danger: true, open: true, do: func() {
		if !w.git.repoIsCurrent(rs, gen) {
			return
		}
		w.startGitMutationFor(rs, "tag -d", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.DeleteTag(ctx, tag)
		}, func(err error) {
			if w.git.isActiveRepoState(rs) {
				w.gitIntegrationDone(err, "tag -d", locales.GitTagDeleted(tag))
			}
		})
	}}
}

func (w *Workbench) askDeleteBranch(it branchItem) {
	title, body := locales.GitBranchDeleteAsk(it.name()), ""
	if it.branch.Remote {
		title, body = locales.GitBranchRemoteDeleteAsk(it.name()), locales.GitBranchRemoteDeleteBody()
	}
	rs := w.git.repoState
	gen := rs.gen
	confirm := func() {
		if !w.git.repoIsCurrent(rs, gen) || rs.repo == nil {
			return
		}
		if it.branch.Remote {
			w.deleteRemoteBranch(it)
			return
		}
		w.deleteLocalBranch(it.branch, false)
	}
	w.ask = &askRequest{title: title, body: body, confirm: locales.ActionDelete(), danger: true, open: true, do: confirm}
}

func (w *Workbench) deleteLocalBranch(branch gitx.Branch, force bool) {
	rs := w.git.repoState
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
		if !w.git.isActiveRepoState(rs) {
			return
		}
		switch {
		case errors.Is(err, gitx.ErrNotMerged) && !force:
			w.ask = &askRequest{title: locales.GitBranchNotMerged(branch.Name), confirm: locales.ActionDelete(), danger: true,
				open: true, do: func() {
					if w.git.repoIsCurrent(rs, gen) {
						w.deleteLocalBranch(branch, true)
					}
				}}
		case err != nil:
			w.gitFailed(err, "branch delete")
		case commit == "":
			w.toast(locales.GitBranchDeleted(branch.Name))
		default:
			w.toastAction(locales.GitBranchDeleted(branch.Name), locales.GitBranchRestore(), func() {
				if w.git.repoIsCurrent(rs, gen) {
					w.restoreGitBranch(branch.Name, commit)
				}
			})
		}
	})
}

func (w *Workbench) restoreGitBranch(name, commit string) {
	rs := w.git.repoState
	w.startGitMutationFor(rs, "branch restore", false, func(ctx context.Context, repo *gitx.Repo) error {
		return repo.CreateBranch(ctx, name, commit, false)
	}, func(err error) {
		if w.git.isActiveRepoState(rs) {
			w.gitIntegrationDone(err, "branch restore", locales.GitBranchRestored(name))
		}
	})
}

func (w *Workbench) deleteRemoteBranch(it branchItem) {
	rs := w.git.repoState
	if rs.repo == nil {
		return
	}
	root := rs.repo.Root()
	name := strings.TrimPrefix(it.branch.Name, it.remote+"/")
	ref := "refs/heads/" + name
	line := shellLine([]string{"git", "push", "--no-follow-tags", "--delete", "--", it.remote, ref}, w.goos)
	w.startGitRemoteFor(rs, remotePush, "push --delete", false, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		return repo.DeleteRemoteBranch(ctx, it.remote, name, progress)
	}, func(err error) {
		if !w.git.isActiveRepoState(rs) {
			return
		}
		if errors.Is(err, gitx.ErrAuthRequired) {
			w.offerGitTerminal(root, line)
			return
		}
		w.gitIntegrationDone(err, "push --delete", locales.GitBranchDeleted(it.name()))
	})
}

func (w *Workbench) commitRefMenuEntries(cm gitx.LogCommit) []menuEntry {
	busy, blocked := w.git.writeBlocked(), w.git.integrationBlocked()
	note := ""
	if blocked {
		note = locales.GitOperationInProgress()
	}
	entries := []menuEntry{
		{Sep: true},
		{Icon: icons.Pin, Label: locales.GitTagNew(), Disabled: busy, Do: func() { w.openTagForm(cm.Hash) }},
		{Icon: icons.NewBranch, Label: locales.GitBranchFrom(), Disabled: busy, Do: func() { w.openBranchForm(cm.Hash, "") }},
		{Icon: icons.Commit, Label: locales.GitCheckoutCommit(), Disabled: busy || blocked, Note: note, Do: func() { w.confirmRevision(cm.Hash, cm.Short) }},
		{Icon: icons.Push, Label: locales.GitPushHere(), Disabled: busy || blocked, Note: note, Do: func() { w.openPushForm(cm.Hash, true) }},
	}
	var tags []string
	for _, ref := range cm.Refs {
		if ref.Kind == gitx.RefTag {
			tags = append(tags, ref.Name)
		}
	}
	for _, tag := range tags {
		actions := []menuEntry{
			{Icon: icons.Push, Label: locales.GitTagPush(), Disabled: busy || blocked, Note: note, Do: func() { w.openTagPush(tag) }},
			{Icon: icons.Delete, Label: locales.GitTagDelete(), Danger: true, Disabled: busy, Do: func() { w.askDeleteTag(tag) }},
		}
		if len(tags) == 1 {
			entries = append(entries, actions...)
		} else {
			entries = append(entries, menuEntry{Icon: icons.Pin, Label: tag, Sub: actions})
		}
	}
	return entries
}
