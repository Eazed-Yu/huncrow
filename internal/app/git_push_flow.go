package app

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func protectedPushTarget(branch string) bool {
	branch = strings.TrimPrefix(branch, "refs/heads/")
	return branch == "main" || branch == "master"
}

func confirmForcePush(o gitx.RemoteOptions, confirm bool) bool {
	return o.Force && confirm
}

func (w *Workbench) confirmGitPush(s *gitPushForm) {
	o := s.options()
	if !s.canPush() || w.git.writeBlocked() || w.git.integrationBlocked() {
		return
	}
	if !confirmForcePush(o, w.set.GitConfirmForcePush) {
		w.form = nil
		w.runGitPush(o, true)
		return
	}
	body := locales.GitPushForceBody()
	if protectedPushTarget(o.Branch) {
		body += "\n" + locales.GitPushForceProtected(o.Branch)
	}
	w.ask = &askRequest{
		title: locales.GitPushForceTitle(o.Remote, o.Branch), body: body, confirm: locales.GitPush(),
		danger: true, open: true, do: func() {
			if w.form == s.form && s.options() == o && !w.git.integrationBlocked() {
				w.form = nil
				w.runGitPush(o, true)
			}
		},
	}
}

func canUpdateForPush(st gitx.Status, o gitx.RemoteOptions) bool {
	branch := strings.TrimPrefix(o.Source, "refs/heads/")
	target := strings.TrimPrefix(o.Branch, "refs/heads/")
	upstream := strings.TrimPrefix(st.Upstream, "refs/remotes/")
	return strings.HasPrefix(o.Source, "refs/heads/") && !st.Detached && st.Branch != "" && branch == st.Branch && o.Remote != "" && target != "" &&
		upstream == o.Remote+"/"+target
}

func (w *Workbench) runGitPush(o gitx.RemoteOptions, canRetry bool) {
	rs := w.git.repoState
	if rs.repo == nil {
		return
	}
	root, shell := rs.repo.Root(), w.goos
	line := ""
	w.startGitRemoteFor(rs, remotePush, "push", true, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		err := repo.Push(ctx, o, progress)
		if errors.Is(err, gitx.ErrAuthRequired) {
			line = shellLine(repo.CommandLine("push", o), shell)
		}
		return err
	}, func(err error) {
		if !w.git.isActiveRepoState(rs) {
			return
		}
		switch {
		case errors.Is(err, gitx.ErrAuthRequired):
			w.offerGitTerminal(root, line)
		case errors.Is(err, gitx.ErrPushRejected):
			w.showRejectedPush(o, canRetry)
		default:
			w.gitIntegrationDone(err, "push", locales.GitPushDone())
		}
	})
}

func (w *Workbench) showRejectedPush(o gitx.RemoteOptions, allowRetry bool) {
	g := &w.git
	canRetry := allowRetry && canUpdateForPush(g.status, o) && !g.integrationBlocked()
	d := &formDialog{id: "push-rejected-dialog", title: locales.GitPushRejectedTitle()}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		if !canRetry {
			if allowRetry {
				ui.Text(c, locales.GitPushRetryUnavailable()).FontSize(theme.FontUI).TextColor(p.Text2)
			}
			return
		}
		ui.Row(c).Gap(theme.Space8).Children(func() {
			textButton(c.Key("push-merge-retry"), p, locales.GitPushMergeRetry(), buttonPrimary).
				OnClick(func() { w.retryRejectedPush(o, gitx.UpdateMerge) })
			textButton(c.Key("push-rebase-retry"), p, locales.GitPushRebaseRetry(), buttonPrimary).
				OnClick(func() { w.retryRejectedPush(o, gitx.UpdateRebase) })
		})
	}
	w.showGitForm(d)
}

func (w *Workbench) retryRejectedPush(o gitx.RemoteOptions, method gitx.UpdateMethod) {
	if !canUpdateForPush(w.git.status, o) || w.git.integrationBlocked() {
		w.toast(locales.GitPushRetryUnavailable())
		return
	}
	w.form = nil
	w.runGitUpdate(gitx.UpdateOptions{Method: method, AutoStash: w.set.GitAutoStash}, func(success bool) {
		if next, ok := pushAfterUpdate(w.git.status, o, success); ok {
			w.runGitPush(next, false)
		}
	})
}

func pushAfterUpdate(st gitx.Status, o gitx.RemoteOptions, success bool) (gitx.RemoteOptions, bool) {
	// Fetch may refresh the lease. A retry integrates first and pushes
	// without force, so it cannot overwrite new concurrent remote work.
	o.Force = false
	return o, success && st.Operation.Kind == gitx.OpNone && canUpdateForPush(st, o)
}

func (w *Workbench) pushUpdateFirst(s *gitPushForm) {
	if !canUpdateForPush(w.git.status, s.options()) || w.git.writeBlocked() || w.git.integrationBlocked() {
		return
	}
	rs := w.git.repoState
	gen := rs.gen
	w.openUpdateForm(func(_ bool) {
		if w.git.repoIsCurrent(rs, gen) {
			w.showGitForm(s.form)
			w.refreshPushPreview(s)
		}
	})
}
