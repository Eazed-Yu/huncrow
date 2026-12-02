package app

import (
	"context"
	"errors"
	"net/mail"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type commitRequest struct {
	message, head string
	options       gitx.CommitOptions
	mode          commitMode
}

type commitOutcome struct {
	message    string
	messageErr error
}

func (req commitRequest) execute(ctx context.Context, repo *gitx.Repo) (commitOutcome, error) {
	if err := repo.Commit(ctx, req.message, req.options); err != nil {
		return commitOutcome{}, err
	}
	detail, err := repo.CommitDetails(ctx, "HEAD")
	return commitOutcome{message: gitCommitMessage(detail), messageErr: err}, nil
}

func (w *Workbench) runCommit(req commitRequest) {
	g := &w.git
	rs := g.repoState
	if rs.repo == nil || rs.conflicts > 0 || rs.status.Head != req.head {
		w.toast(locales.GitCommitHeadChanged())
		return
	}
	var outcome commitOutcome
	if w.startGitMutationFor(rs, "commit", true, func(ctx context.Context, repo *gitx.Repo) error {
		var err error
		outcome, err = req.execute(ctx, repo)
		return err
	}, func(err error) {
		if w.git.isActiveRepoState(rs) {
			w.finishCommit(req, outcome, err)
		}
	}) {
		g.commitAttemptStarted()
	}
}

func (w *Workbench) finishCommit(req commitRequest, outcome commitOutcome, err error) {
	g := &w.git
	if err != nil {
		if errors.Is(err, gitx.ErrNoIdentity) && w.openGitIdentity(func() { w.runCommit(req) }) {
			w.logf(outputGit, true, locales.OutputGitCommandFailed("commit", gitMessage(err)))
			return
		}
		w.gitFailed(err, "commit")
		if !req.options.NoVerify && mayBeCommitHookFailure(err) {
			w.openCommitHookError(req, commitHookOutput(err))
		}
		return
	}
	editor := &g.commitEditor
	if outcome.messageErr == nil {
		editor.rememberMessage(outcome.message)
	} else if !errors.Is(outcome.messageErr, context.Canceled) {
		w.logf(outputGit, true, locales.OutputGitCommandFailed("show", gitMessage(outcome.messageErr)))
	}
	editor.cycle = nil
	if g.msg == req.message {
		g.msg, editor.edited = editor.template, false
	}
	editor.amendDraft = ""
	w.invalidateCommitEditor()
	subject, _, _ := strings.Cut(strings.TrimSpace(req.message), "\n")
	w.toast(locales.GitCommitDone(subject))
	if req.mode == commitAndPush {
		w.openPushForm("", false)
	}
}

// Git exposes hook rejection as exit status 1, also used for known commit errors.
func mayBeCommitHookFailure(err error) bool {
	var exit interface {
		error
		ExitCode() int
	}
	if errors.Is(err, context.Canceled) || !errors.As(err, &exit) || exit.ExitCode() != 1 ||
		errors.Is(err, gitx.ErrLocked) || errors.Is(err, gitx.ErrConflicts) {
		return false
	}
	message := strings.ToLower(commitHookOutput(err))
	for _, known := range []string{"nothing to commit", "no changes added to commit", "empty commit message", "would make it empty", "failed to sign", "could not write", "fatal:"} {
		if strings.Contains(message, known) {
			return false
		}
	}
	return true
}

func commitHookOutput(err error) string {
	var exit interface {
		error
		ExitCode() int
	}
	if !errors.As(err, &exit) {
		return gitMessage(err)
	}
	message := strings.TrimPrefix(err.Error(), "gitx: ")
	before, after, found := strings.Cut(message, exit.Error())
	if !found {
		return strings.TrimSpace(message)
	}
	return strings.TrimSpace(strings.TrimSuffix(before, ": ") + after)
}

func (w *Workbench) openCommitHookError(req commitRequest, output string) {
	d := &formDialog{id: "commit-hook-error", title: locales.GitCommitHookFailed(), primary: locales.GitCommitSkipHooks(),
		cancelLabel: locales.ActionClose(), wide: true, danger: true}
	d.body = func(c *ui.Context, p *theme.Palette, _ *formDialog) {
		ui.Text(c, locales.GitCommitHookHint()).FontSize(theme.FontUI).TextColor(p.Text2)
		if output != "" {
			ui.Scroll(c.Key("commit-hook-output")).MaxHeight(theme.GitRevisionListHeight).AlignItems(ui.Stretch).
				Padding(theme.Space8).Background(p.Base).Radius(theme.RadiusM).Children(func() {
				ui.Text(c, output).Font(theme.CodeFont).FontSize(theme.FontSmall).TextColor(p.Text).MinWidth(0)
			})
		}
	}
	d.submit = func() {
		w.form = nil
		req.options.NoVerify = true
		w.runCommit(req)
	}
	w.showGitForm(d)
}

func (w *Workbench) setGitIdentity() { w.openGitIdentity(nil) }

func (w *Workbench) openGitIdentity(retry func()) bool {
	g := &w.git
	if g.repo == nil {
		return false
	}
	d, fill := w.gitIdentityForm(retry, func(d *formDialog, id gitx.Identity, global bool, saved func()) {
		w.submitGitForm(d, "config", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.SetIdentity(ctx, id, global)
		}, saved)
	})
	w.showGitForm(d)
	if w.form != d {
		return false
	}
	gitFormRead(w, d, func(repo *gitx.Repo, ctx context.Context) (gitx.Identity, error) { return repo.Identity(ctx) },
		func(id gitx.Identity, err error) {
			if err != nil {
				d.err = gitMessage(err)
				return
			}
			fill(id)
		})
	return true
}

func (w *Workbench) gitIdentityForm(retry func(), save func(*formDialog, gitx.Identity, bool, func())) (*formDialog, func(gitx.Identity)) {
	editor := &w.git.commitEditor
	name, email := editor.identity.Name, editor.identity.Email
	scope := 0
	d := &formDialog{id: "identity-dialog", title: locales.GitIdentityTitle(), primary: locales.GitIdentitySave()}
	d.rules = []formRule{requiredField(&name), {&email, func() string {
		value := strings.TrimSpace(email)
		parsed, err := mail.ParseAddress(value)
		if err != nil || parsed.Address != value {
			return locales.GitIdentityEmailInvalid()
		}
		return ""
	}}}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		d.field(c, p, "identity-name", locales.GitIdentityName(), &name, true)
		d.field(c, p, "identity-email", locales.GitIdentityEmail(), &email, false)
		Pills(c.Key("identity-scope"), locales.GitIdentityScope(), &scope, []Pill{
			{Text: locales.GitIdentityLocal()},
			{Text: locales.GitIdentityGlobal()},
		})
	}
	d.submit = func() {
		id := gitx.Identity{Name: strings.TrimSpace(name), Email: strings.TrimSpace(email)}
		global := scope == 1
		save(d, id, global, func() {
			editor.identity, editor.identityKnown = id, true
			w.invalidateCommitEditor()
			if retry != nil {
				retry()
			}
		})
	}
	return d, func(id gitx.Identity) {
		if !d.edited[&name] {
			name = id.Name
		}
		if !d.edited[&email] {
			email = id.Email
		}
	}
}

func (w *Workbench) gitIdentityNotice(c *ui.Context, p *theme.Palette) {
	s := &w.git.commitEditor
	if !s.identityKnown || s.identity != (gitx.Identity{}) {
		return
	}
	ui.Row(c.Key("git-identity-notice")).MinWidth(0).Gap(theme.Space6).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icons.Warning).FontSize(theme.IconSmall).TextColor(p.Warning).Shrink(0)
		ui.Text(c, locales.GitIdentityMissing()).FontSize(theme.FontSmall).TextColor(p.Text2).Grow(1).MinWidth(0)
		IconButton{Icon: icons.Edit, Label: locales.GitIdentityTitle(), Disabled: w.git.writeBlocked()}.
			Build(c.Key("git-set-identity")).OnClick(w.setGitIdentity)
	})
}
