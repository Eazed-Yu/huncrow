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
	rs := s.targetRepo(w)
	o := s.options()
	if rs == nil || !s.canPush() || rs.writeBlocked() || rs.integrationBlocked() {
		return
	}
	if !confirmForcePush(o, w.set.GitConfirmForcePush) {
		w.form = nil
		w.runGitPushFor(rs, o, true)
		return
	}
	body := locales.GitPushForceBody()
	if protectedPushTarget(o.Branch) {
		body += "\n" + locales.GitPushForceProtected(o.Branch)
	}
	gen := rs.gen
	w.ask = &askRequest{
		title: locales.GitPushForceTitle(o.Remote, o.Branch), body: body, confirm: locales.GitPush(),
		danger: true, open: true, do: func() {
			if w.form == s.form && s.options() == o && w.git.repoValid(rs, gen) && !rs.integrationBlocked() {
				w.form = nil
				w.runGitPushFor(rs, o, true)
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
	w.runGitPushFor(w.git.repoState, o, canRetry)
}

func (w *Workbench) runGitPushFor(rs *repoState, o gitx.RemoteOptions, canRetry bool) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil || rs.repo == nil {
		return
	}
	gen, root, shell := rs.gen, rs.repo.Root(), w.goos
	line := ""
	w.startGitRemoteFor(rs, remotePush, "push", true, func(ctx context.Context, repo *gitx.Repo, progress func(string)) error {
		err := repo.Push(ctx, o, progress)
		if errors.Is(err, gitx.ErrAuthRequired) {
			line = shellLine(repo.CommandLine("push", o), shell)
		}
		return err
	}, func(err error) {
		if !w.git.repoValid(rs, gen) {
			return
		}
		switch {
		case errors.Is(err, gitx.ErrAuthRequired):
			w.offerGitTerminalFor(rs, root, line)
		case errors.Is(err, gitx.ErrPushRejected):
			w.showRejectedPushFor(rs, o, canRetry)
		default:
			w.gitIntegrationDoneFor(rs, err, "push", locales.GitPushDone())
		}
	})
}

func (w *Workbench) showRejectedPush(o gitx.RemoteOptions, allowRetry bool) {
	w.showRejectedPushFor(w.git.repoState, o, allowRetry)
}

func (w *Workbench) showRejectedPushFor(rs *repoState, o gitx.RemoteOptions, allowRetry bool) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil {
		return
	}
	canRetry := allowRetry && canUpdateForPush(rs.status, o) && !rs.integrationBlocked()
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
				OnClick(func() { w.retryRejectedPushFor(rs, o, gitx.UpdateMerge) })
			textButton(c.Key("push-rebase-retry"), p, locales.GitPushRebaseRetry(), buttonPrimary).
				OnClick(func() { w.retryRejectedPushFor(rs, o, gitx.UpdateRebase) })
		})
	}
	w.showGitFormFor(rs, d)
}

func (w *Workbench) retryRejectedPush(o gitx.RemoteOptions, method gitx.UpdateMethod) {
	w.retryRejectedPushFor(w.git.repoState, o, method)
}

func (w *Workbench) retryRejectedPushFor(rs *repoState, o gitx.RemoteOptions, method gitx.UpdateMethod) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil || !canUpdateForPush(rs.status, o) || rs.integrationBlocked() {
		w.toast(locales.GitPushRetryUnavailable())
		return
	}
	gen := rs.gen
	w.form = nil
	w.runGitUpdateFor(rs, gitx.UpdateOptions{Method: method, AutoStash: w.set.GitAutoStash}, func(success bool) {
		if !w.git.repoValid(rs, gen) {
			return
		}
		if next, ok := pushAfterUpdate(rs.status, o, success); ok {
			w.runGitPushFor(rs, next, false)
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
	rs := s.targetRepo(w)
	if rs == nil || !canUpdateForPush(rs.status, s.options()) || rs.writeBlocked() || rs.integrationBlocked() {
		return
	}
	gen := rs.gen
	w.openUpdateFormFor(rs, func(_ bool) {
		if w.git.repoValid(rs, gen) {
			w.showGitFormFor(rs, s.form)
			w.refreshPushPreview(s)
		}
	})
}
