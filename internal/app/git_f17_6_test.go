package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/settings"
)

func TestGitCommitRequestOptions(t *testing.T) {
	g := newTestGitState()
	now := time.Unix(200, 0)
	original := now.Add(-time.Minute)
	g.last.When = original
	g.commitEditor.signDefault = true
	s := settings.Settings{GitSignoff: true}
	if got := g.commitRequestOptions(s, now); !got.Signoff || got.Sign || !got.Date.IsZero() {
		t.Fatalf("unavailable signing defaults = %+v", got)
	}
	g.commitEditor.signReady = true
	if got := g.commitRequestOptions(s, now); !got.Sign {
		t.Fatalf("Git signing default = %+v", got)
	}
	g.commitEditor.signDefault = false
	s.GitCommitSign = true
	g.commitOptions = session.GitCommit{
		Amend: true, Signoff: session.GitCommitOff, Author: " Example <a@example.com> ",
	}
	g.commitOptions.NoVerify = true
	got := g.commitRequestOptions(s, now)
	if !got.Sign || got.Signoff || !got.Amend || !got.NoVerify || got.Date != original || got.Author != "Example <a@example.com>" {
		t.Fatalf("amend options = %+v", got)
	}
	g.commitAttemptStarted()
	g.commitOptions.Sign = session.GitCommitOff
	g.commitOptions.AuthorNow = true
	if got := g.commitRequestOptions(s, now); got.Date != now || got.NoVerify || got.Sign {
		t.Fatalf("next commit options = %+v", got)
	}
	for _, bad := range []string{"Example", "Example <x>", "Example\n <a@example.com>", "Example <a@example.com> <b@example.com>"} {
		if validCommitAuthor(bad) {
			t.Errorf("invalid author %q accepted", bad)
		}
	}
}

func TestGitCommitTemplateAndAmendDraft(t *testing.T) {
	w := &Workbench{git: newTestGitState()}
	g := &w.git
	g.commitEditor.template = "Template\n"
	g.fillCommitTemplate()
	if g.msg != "Template\n" {
		t.Fatalf("message after template prefill = %q", g.msg)
	}
	g.setCommitMessage("")
	g.fillCommitTemplate()
	if g.msg != "" {
		t.Fatalf("template overwrote deliberately cleared message: %q", g.msg)
	}
	g.setCommitMessage("draft")
	w.setCommitAmend(true)
	if !g.commitOptions.Amend || g.msg != "draft" {
		t.Fatalf("amend changed existing draft to %q", g.msg)
	}
	g.setCommitMessage("amending")
	w.setCommitAmend(false)
	if g.commitOptions.Amend || g.msg != "draft" {
		t.Fatalf("disabling amend restored %q", g.msg)
	}
	g.commitEditor.closeRepo()
	if !g.commitEditor.edited || g.msg != "draft" {
		t.Fatal("repository reopen lost workspace draft state")
	}
}

func TestGitCommitMessagePicker(t *testing.T) {
	g := gitState{}
	g.setCommitMessage("another draft")
	g.chooseCommitMessage("older local")
	if g.commitEditor.local[0] != "another draft" || g.msg != "older local" {
		t.Fatalf("choosing from history lost a draft: %q, %q", g.msg, g.commitEditor.local)
	}
	picker := &commitMessagePicker{}
	picker.filter([]string{"first", "older", "oldest"})
	if *picker.list.Selected != 0 {
		t.Fatal("history should select its first result on open")
	}
	picker.list.Choose(1)
	const signed = "older\n\nSigned-off-by: Fixture <fixture@example.invalid>"
	picker.filter([]string{"new", "first", signed, "oldest"})
	if *picker.list.Selected != 2 {
		t.Fatal("asynchronous history should preserve the selected message")
	}
	picker.query = "old"
	picker.filter([]string{"new", "first", signed, "oldest"})
	if *picker.list.Selected != 0 || !slices.Equal(picker.visible, []string{signed, "oldest"}) {
		t.Fatalf("history selection after search = %d (%q)", *picker.list.Selected, picker.visible)
	}
}

func TestGitCommitMissingIdentityOpensForm(t *testing.T) {
	repo, _, _, _ := gitEditorFeatureFixture(t)
	w := &Workbench{git: newTestGitState()}
	w.git.repo, w.git.ctx = repo, t.Context()
	w.git.msg = "draft"
	w.finishCommit(commitRequest{message: "draft"}, commitOutcome{}, fmt.Errorf("commit: %w", gitx.ErrNoIdentity))
	if w.form == nil || w.form.id != "identity-dialog" || w.git.msg != "draft" {
		t.Fatalf("missing Git identity did not open a form while preserving the draft: %+v", w.form)
	}
	if len(w.toasts) != 0 {
		t.Fatalf("identity dialog also produced a toast: %+v", w.toasts)
	}
}

func TestGitCommitIdentityFormRetry(t *testing.T) {
	w := &Workbench{}
	w.git.commitEditor.identity.Name = "Configured"
	tries, succeed := 0, false
	want := gitx.Identity{Name: "Edited", Email: "person@example.com"}
	d, fill := w.gitIdentityForm(func() { tries++ }, func(d *formDialog, got gitx.Identity, global bool, done func()) {
		if got != want || global {
			t.Fatalf("saved identity = %+v, global = %t", got, global)
		}
		if succeed {
			done()
		} else {
			d.err = "permission denied"
		}
	})
	if d.id != "identity-dialog" || d.canSubmit() || *d.rules[0].value != "Configured" {
		t.Fatalf("form did not prefill known name or require an email: %+v", d)
	}
	name := d.rules[0].value
	*name = want.Name
	d.edit(name)
	fill(gitx.Identity{Name: "On disk", Email: want.Email})
	d.trySubmit()
	if d.err == "" || tries != 0 {
		t.Fatal("failed identity write unexpectedly retried the commit")
	}
	succeed = true
	d.trySubmit()
	if tries != 1 || !w.git.commitEditor.identityKnown || w.git.commitEditor.identity != want {
		t.Fatalf("retry count %d and identity %+v", tries, w.git.commitEditor.identity)
	}
}

type testGitExitOne struct{}

func (testGitExitOne) Error() string { return "exit status 1" }
func (testGitExitOne) ExitCode() int { return 1 }

func TestGitCommitHookOutput(t *testing.T) {
	err := fmt.Errorf("gitx: hook stderr: %w\nhook stdout", testGitExitOne{})
	if output := commitHookOutput(err); output != "hook stderr\nhook stdout" || !mayBeCommitHookFailure(err) {
		t.Fatalf("captured hook output = %q, hook retry = %t", output, mayBeCommitHookFailure(err))
	}
	if mayBeCommitHookFailure(fmt.Errorf("gitx: %w\nnothing to commit", testGitExitOne{})) ||
		mayBeCommitHookFailure(gitx.ErrNoIdentity) {
		t.Fatal("non-hook failures unexpectedly offer a bypass")
	}
}

func TestGitAutoFetchWritePausesAndClose(t *testing.T) {
	s := settings.Defaults()
	for _, open := range []bool{false, true} {
		for _, trust := range []bool{false, true} {
			got := gitAutoFetchInterval(open, trust, s)
			if (got > 0) != (open && trust) || open && trust && got != time.Duration(s.GitAutoFetchPeriod)*time.Second {
				t.Fatalf("open = %t trust = %t, interval = %v", open, trust, got)
			}
		}
	}
	state := &gitAutoFetchState{}
	defer state.stop()
	started := make(chan struct{}, 1)
	exited := make(chan struct{}, 1)
	fetch := func(ctx context.Context) error {
		started <- struct{}{}
		<-ctx.Done()
		exited <- struct{}{}
		return ctx.Err()
	}
	state.reconfigure(time.Millisecond, false, fetch)
	short := time.NewTimer(25 * time.Millisecond)
	defer short.Stop()
	select {
	case <-started:
		t.Fatal("disabled fetcher ran")
	case <-short.C:
	}
	resumeOne, resumeTwo := state.pauseWrite(), state.pauseWrite()
	old := state.fetcher
	state.reconfigure(2*time.Millisecond, true, fetch)
	if state.fetcher == old {
		t.Fatal("period change did not replace the fetcher")
	}
	resumeOne()
	short.Reset(25 * time.Millisecond)
	select {
	case <-started:
		t.Fatal("fetcher ran before both writes finished")
	case <-short.C:
	}
	resumeTwo()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("fetch did not resume after both writes finished")
	}
	state.stop()
	select {
	case <-exited:
	default:
		t.Fatal("Close returned before canceling the active fetch")
	}
}

func TestGitAutoFetchFailureState(t *testing.T) {
	state := &gitAutoFetchState{}
	defer state.stop()
	state.reconfigure(time.Millisecond, true, func(context.Context) error { return gitx.ErrAuthRequired })
	timeout := time.After(time.Second)
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		if when, err := state.last(); !when.IsZero() {
			if !errors.Is(err, gitx.ErrAuthRequired) {
				t.Fatalf("auto-fetch error = %v", err)
			}
			return
		}
		select {
		case <-ticker.C:
		case <-timeout:
			t.Fatal("automatic fetch failure was not recorded")
		}
	}
}

func TestGitForcePushConfirmationSetting(t *testing.T) {
	if confirmForcePush(gitx.RemoteOptions{Force: true}, false) ||
		!confirmForcePush(gitx.RemoteOptions{Force: true}, true) ||
		confirmForcePush(gitx.RemoteOptions{}, true) {
		t.Fatal("force push confirmation is not controlled by the setting")
	}
}

func TestGitHostingSelectionHintsAndDefaultBranch(t *testing.T) {
	remotes := []gitx.Remote{
		{Name: "origin", FetchURL: "https://github.com/acme/source.git"},
		{Name: "my/team", FetchURL: "git@internal.example:acme/source.git"},
		{Name: "backup", FetchURL: "https://gitlab.com/acme/source.git"},
		{Name: "disk", FetchURL: "/tmp/repo"},
	}
	hints := map[string]string{"INTERNAL.example": "gitlab"}
	build := func(_ string, h gitx.Hosting) string { return h.CompareURL("main", "feature") }
	upstream := hostingLinks(remotes, "refs/remotes/my/team/feature", hints, build)
	if len(upstream) != 1 || upstream[0] != (hostingLink{"my/team", "https://internal.example/acme/source/-/compare/main...feature", gitx.HostGitLab}) {
		t.Fatalf("upstream hosting = %+v", upstream)
	}
	origin := hostingLinks(remotes, "", hints, build)
	if len(origin) != 1 || origin[0].remote != "origin" {
		t.Fatalf("origin hosting = %+v", origin)
	}
	choices := hostingLinks(remotes[1:], "", hints, build)
	if len(choices) != 2 || len(hostingLinks(remotes[3:], "", hints, build)) != 0 {
		t.Fatalf("fallback hosting choices = %+v", choices)
	}
	branches := []gitx.Branch{
		{Name: "master", Commit: "a"}, {Name: "my/team/main", Commit: "b", Remote: true},
		{Name: "my/team/stable", Commit: "c", Remote: true}, {Name: "other/stable", Commit: "d", Remote: true},
	}
	if got := hostingDefaultBranch(branches, "my/team", "c"); got != "stable" {
		t.Fatalf("default branch with remote HEAD = %q", got)
	}
	if got := hostingDefaultBranch(branches, "my/team", ""); got != "main" {
		t.Fatalf("default branch from remote conventions = %q", got)
	}
	if got := hostingDefaultBranch(branches, "other", ""); got != "master" {
		t.Fatalf("default branch from local conventions = %q", got)
	}
	if got := hostingDefaultBranch(branches[2:], "other", ""); got != "" {
		t.Fatalf("default branch without HEAD or conventions = %q", got)
	}
}
