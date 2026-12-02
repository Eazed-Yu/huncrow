package app

import (
	"slices"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
)

func TestGitCommitHistoryPrefersGitTrailers(t *testing.T) {
	const subject = "f176 test commit"
	const signed = subject + "\n\nSigned-off-by: Fixture <fixture@example.invalid>"
	const coauthored = signed + "\nCo-authored-by: Other Author\n <other@example.invalid>\nRefs: #17"
	const body = subject + "\n\nContext: keep this paragraph.\nIt explains the change."
	local := []string{" " + subject + "\n", "session draft", body}
	recent := []string{coauthored, signed, body + "\n\nReviewed-by: Reviewer", "older message"}
	want := []string{coauthored, "session draft", recent[2], "older message"}
	if got := mergeCommitHistory(local, recent); !slices.Equal(got, want) {
		t.Fatalf("combined history = %q, want %q", got, want)
	}
}

func TestGitCommitHistoryRecordsCommittedMessage(t *testing.T) {
	repo, _, _, git := gitEditorFeatureFixture(t)
	git("config", "commit.gpgsign", "false")
	ctx := t.Context()
	id := gitx.Identity{Name: "Fixture", Email: "fixture@example.invalid"}
	if err := repo.SetIdentity(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	req := commitRequest{message: "f176 test commit\n\nBody", options: gitx.CommitOptions{
		AllowEmpty: true, Signoff: true, Author: "Other Author <other@example.invalid>",
	}}
	outcome, err := req.execute(ctx, repo)
	if err != nil || outcome.messageErr != nil {
		t.Fatalf("commit: %v, read committed message: %v", err, outcome.messageErr)
	}
	w := &Workbench{}
	w.git.msg = req.message
	w.finishCommit(req, outcome, nil)
	want := []string{req.message + "\n\nSigned-off-by: Fixture <fixture@example.invalid>"}
	if got := w.git.commitEditor.local; !slices.Equal(got, want) {
		t.Fatalf("session history = %q, want %q", got, want)
	}
	w.git.setCommitMessage(req.message)
	w.git.chooseCommitMessage("another message")
	if got := w.git.commitEditor.local; !slices.Equal(got, want) {
		t.Fatalf("draft displaced actual Git message: %q, want %q", got, want)
	}
}

func TestGitCommitHistoryRestoresDraft(t *testing.T) {
	const draft = " draft text\nmore text "
	g := gitState{}
	g.setCommitMessage(draft)
	g.commitEditor.recent = []string{"newest", "older"}
	for _, step := range []struct {
		delta int
		want  string
	}{
		{1, draft}, {-1, "newest"}, {1, draft}, {-1, "newest"},
		{-1, "older"}, {-1, "older"}, {1, "newest"}, {1, draft}, {1, draft},
	} {
		g.cycleCommitMessage(step.delta)
		if g.msg != step.want {
			t.Fatalf("step %d yielded %q, want %q", step.delta, g.msg, step.want)
		}
	}
	if !g.commitEditor.edited || g.commitEditor.cycle != nil {
		t.Fatal("returning to the draft did not restore its edit state and end navigation")
	}
}

func TestGitCommitHistoryEditResetsNavigation(t *testing.T) {
	g := gitState{msg: "template"}
	g.commitEditor.recent = []string{"newest", "older"}
	g.cycleCommitMessage(-1)
	g.cycleCommitMessage(1)
	if g.msg != "template" || g.commitEditor.edited {
		t.Fatalf("unedited template restored as %q, edited=%v", g.msg, g.commitEditor.edited)
	}
	g.cycleCommitMessage(-1)
	g.cycleCommitMessage(-1)
	g.setCommitMessage("edited history item")
	g.cycleCommitMessage(-1)
	if g.msg != "newest" {
		t.Fatalf("navigation did not restart at newest after editing: %q", g.msg)
	}
	g.cycleCommitMessage(1)
	if g.msg != "edited history item" {
		t.Fatalf("edited message was lost: %q", g.msg)
	}
}

func TestGitCommitHistoryPickerRetainsBrowsingDraft(t *testing.T) {
	g := gitState{}
	g.setCommitMessage("original draft")
	g.commitEditor.recent = []string{"newest", "older"}
	g.cycleCommitMessage(-1)
	g.chooseCommitMessage("older")
	if g.msg != "older" || !slices.Equal(g.commitEditor.local, []string{"original draft"}) {
		t.Fatalf("picker result = %q, saved drafts = %q", g.msg, g.commitEditor.local)
	}
}
