package app

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
	"github.com/egoist/mygo/ui"
)

func TestGitFormValidationKeysAndReadGeneration(t *testing.T) {
	w := &Workbench{git: newTestGitState()}
	var value string
	submits, cancels, stopped := 0, 0, 0
	d := &formDialog{
		id: "test-form", title: "Fields", primary: "Apply",
		rules:  []formRule{requiredField(&value)},
		submit: func() { submits++ }, cancel: func() { cancels++ },
		body: func(c *ui.Context, p *theme.Palette, d *formDialog) { d.field(c, p, "name", "Name", &value, true) },
	}
	w.showForm(d)
	tt := ui.NewTester(func(c *ui.Context) { w.formView(c, theme.Of(c)) }, 900, 700)
	if d.canSubmit() || tt.HasText(locales.GitFieldRequired()) {
		t.Fatal("blank form opened enabled or with an error")
	}
	tt.Key(0, ui.KeyEnter)
	if submits != 0 || !tt.HasText(locales.GitFieldRequired()) {
		t.Fatal("Enter did not show the missing-field error without submitting")
	}
	tt.Type("topic")
	tt.Key(0, ui.KeyEnter)
	if value != "topic" || submits != 1 {
		t.Fatalf("Enter submitted %d times with %q", submits, value)
	}
	d.running = true
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyEscape)
	if submits != 1 || cancels != 0 || w.form != d || !d.open {
		t.Fatal("a noncancelable running form was submitted or dismissed")
	}
	d.cancelRunning = func() { stopped++ }
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	if stopped != 1 || cancels != 0 || w.form != d {
		t.Fatal("Esc did not cancel only the running operation")
	}
	d.running = false
	tt.Frame()
	d.generation, w.git.gen = 3, 4
	if !w.gitFormCurrent(d, 3, 4) || w.gitFormCurrent(d, 2, 4) || w.gitFormCurrent(d, 3, 3) {
		t.Fatal("form accepted a stale query/repository generation")
	}
	tt.Key(0, ui.KeyEscape)
	if cancels != 1 || w.form != nil || w.gitFormCurrent(d, 3, 4) {
		t.Fatal("Esc did not close the idle form and invalidate its result")
	}
	n := refFormName{value: "newer", checked: "older"}
	if n.validation() == "" {
		t.Fatal("an input edit reused validation for the previous reference name")
	}
}

func TestGitFormRevealsOnlyEditedFieldValidation(t *testing.T) {
	w := &Workbench{}
	var name, url string
	d := &formDialog{id: "edited-form", title: "Remote", primary: "Save", submit: func() {}}
	d.rules = []formRule{requiredField(&name), {&url, func() string { return "Invalid URL" }}}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		d.field(c, p, "name", "Remote name", &name, true)
		d.field(c, p, "url", "Remote URL", &url, false)
	}
	w.showForm(d)
	tt := ui.NewTester(func(c *ui.Context) { w.formView(c, theme.Of(c)) }, 900, 700)
	if !tt.Focused("Remote name") {
		t.Fatal("the first input did not receive focus")
	}
	tt.Key(0, ui.KeyTab)
	tt.Type("https")
	if !tt.HasText("Invalid URL") || tt.HasText(locales.GitFieldRequired()) {
		t.Fatalf("after editing only the URL, messages = %v", tt.Texts())
	}
	d.err = "Repository read failed"
	tt.Frame()
	if !tt.HasText(d.err) {
		t.Fatal("the repository error was hidden by form validation")
	}
}

func TestGitDialogFocusFollowsActions(t *testing.T) {
	w := &Workbench{}
	first := 0
	w.showForm(&formDialog{id: "git-actions", title: "Actions", body: func(c *ui.Context, p *theme.Palette, _ *formDialog) {
		textButton(c.Key("first"), p, "First action", buttonPrimary).OnClick(func() { first++ })
	}})
	tt := ui.NewTester(func(c *ui.Context) {
		p := theme.Of(c)
		w.formView(c, p)
		w.askDialog(c, p)
	}, 900, 700)
	tt.Key(0, ui.KeyEnter)
	if first != 1 {
		t.Fatal("the footer stole focus from the first available action")
	}
	w.form = nil
	confirmed := false
	w.ask = &askRequest{open: true, danger: true, title: "Delete item?", confirm: "Delete", do: func() { confirmed = true }}
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	if confirmed || w.ask != nil {
		t.Fatal("Enter did not choose Cancel in the dangerous confirmation")
	}
}

func TestGitCloneDirectoryDerivation(t *testing.T) {
	for source, want := range map[string]string{
		"https://example.com/owner/repo.git":                 "repo",
		"https://example.com/owner/repo/":                    "repo",
		"https://example.com/owner/some%20repo.git?ref=main": "some repo",
		"ssh://git@example.com:2222/owner/repo.git":          "repo",
		"git@example.com:owner/repo.git":                     "repo",
		"git@example.com:repo.git/":                          "repo",
		"C:\\repos\\repo.git\\":                              "repo",
		"https://example.com":                                "",
	} {
		if got := cloneDirName(source); got != want {
			t.Errorf("clone directory for %q = %q, want %q", source, got, want)
		}
	}
	s := gitCloneForm{source: "git@example.com:repo.git", parent: t.TempDir(), name: "repo", depth: "0"}
	if s.validateDepth() != locales.GitCloneDepthInvalid() {
		t.Fatal("clone accepted a depth of zero")
	}
	s.depth = "3"
	s.name = filepath.FromSlash("parent/repo")
	if s.validateName() != locales.GitDirectoryNameInvalid() {
		t.Fatal("clone accepted a multi-component directory name")
	}
}

func TestGitStashRefreshAndConflictAction(t *testing.T) {
	var s gitStashViewState
	s.apply([]gitx.Stash{{Hash: "a"}, {Hash: "b"}})
	s.tab, s.expansion, s.files = gitStashTab, "b", []gitx.CommitFile{{Path: "tracked.txt"}}
	s.apply([]gitx.Stash{{Hash: "b"}, {Hash: "c"}})
	if s.tab != gitStashTab || s.expansion != "b" || len(s.files) != 1 {
		t.Fatal("refresh lost expansion after stash moved to another index")
	}
	s.apply(nil)
	if s.tab != gitGraphTab || s.expansion != "" || len(s.files) != 0 {
		t.Fatal("empty stack retained a visible stale stash")
	}
	if got := stashChangePaths([]gitx.FileStatus{{Path: "new", OrigPath: "old"}, {Path: "old"}}); !slices.Equal(got, []string{"new", "old"}) {
		t.Fatalf("selected stash paths = %v", got)
	}
	w := &Workbench{git: newTestGitState()}
	w.git.repo, w.git.conflicts = &gitx.Repo{}, 1
	w.git.conflictFiles = []gitx.FileStatus{{Path: "dir/merge.txt", Conflict: true}}
	w.gitConflictToast(locales.GitStashConflict())
	toast := w.toasts[0]
	if toast.Title != locales.GitStashConflict() || toast.Action != locales.GitViewConflicts() || toast.Timeout <= 0 {
		t.Fatalf("stash conflict toast = %+v", toast)
	}
	toast.OnAction()
	if d := w.git.conflictDialog; d == nil || !d.open || !slices.Equal(d.selected(), []string{"dir/merge.txt"}) {
		t.Fatal("conflict action did not open the dialog and select the first conflict")
	}
}

func TestGitGraphStashSegment(t *testing.T) {
	w := &Workbench{git: newTestGitState()}
	w.git.graphCollapsed = true
	w.git.stash.apply([]gitx.Stash{{Hash: "a", Message: "Stash A"}, {Hash: "b", Message: "Stash B"}})
	tt := ui.NewTester(func(c *ui.Context) { w.gitGraphPane(c, theme.Of(c), 0, true) }, 300, 380)
	if err := tt.Click(locales.GitStashSectionCount(2)); err != nil {
		t.Fatal(err)
	}
	if w.git.graphCollapsed || w.git.stash.tab != gitStashTab || !tt.HasText("Stash A") {
		t.Fatal("selecting Stash did not open the stash section")
	}
	tt.Key(0, ui.KeyLeft)
	if w.git.stash.tab != gitGraphTab || tt.HasText("Stash A") {
		t.Fatal("keyboard selection did not return to the graph")
	}
	w.git.stash.apply(nil)
	tt.Frame()
	if tt.HasText(locales.GitStashSectionCount(0)) || tt.HasText(locales.GitStashSectionCount(2)) {
		t.Fatal("the empty stash stack left a segment in the graph header")
	}
}

func TestGitBranchPickerSubmenuKeys(t *testing.T) {
	w := &Workbench{git: newTestGitState()}
	w.branches = branchPicker{
		open:      true,
		branches:  []gitx.Branch{{Name: "topic"}},
		collapsed: make(map[string]bool),
		sel:       -1,
	}
	tt := ui.NewTester(func(c *ui.Context) {
		anchor := ui.ButtonBase(c.Key("anchor")).Size(100, 28)
		w.branchPanel(c, theme.Of(c), anchor)
	}, 900, 700)
	tt.Key(0, ui.KeyRight)
	if w.branches.sub.name() != "topic" {
		t.Fatalf("Right did not open the submenu: %+v", w.branches.sub)
	}
	tt.Key(0, ui.KeyEscape)
	if !w.branches.open || w.branches.sub.id != "" {
		t.Fatal("Escape did not return to branches")
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyLeft)
	if !w.branches.open || w.branches.sub.id != "" {
		t.Fatal("Left did not return to branches")
	}
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEnter)
	if w.branches.open {
		t.Fatal("Enter did not invoke the selected submenu action")
	}
}

func TestGitCurrentBranchOpensActions(t *testing.T) {
	w := &Workbench{git: newTestGitState()}
	w.branches = branchPicker{open: true, branches: []gitx.Branch{{Name: "topic", Current: true}}, sel: -1}
	tt := ui.NewTester(func(c *ui.Context) {
		anchor := ui.ButtonBase(c.Key("anchor")).Size(100, 28)
		w.branchPanel(c, theme.Of(c), anchor)
	}, 900, 700)
	tt.Key(0, ui.KeyEnter)
	if !w.branches.open || w.branches.sub.name() != "topic" {
		t.Fatal("Enter did not open actions for the current branch")
	}
	tt.Key(0, ui.KeyEscape)
	if err := tt.Click("topic"); err != nil {
		t.Fatal(err)
	}
	if !w.branches.open || w.branches.sub.name() != "topic" {
		t.Fatal("click did not open actions for the current branch")
	}
}

func TestGitMergeSearchCommitsSelection(t *testing.T) {
	w := &Workbench{}
	s := &mergeFormState{refs: []mergeRef{
		{name: "origin/topic", ref: "refs/heads/origin/topic"},
		{name: "refs/remotes/origin/topic", ref: "refs/remotes/origin/topic"},
	}}
	d := &formDialog{id: "merge-search", title: "Merge", primary: "Confirm", submit: func() {}}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) { s.buildRefs(c.Key("query"), p, d) }
	w.showForm(d)
	tt := ui.NewTester(func(c *ui.Context) { w.formView(c, theme.Of(c)) }, 900, 700)
	tt.Type("rmtstop")
	tt.Key(0, ui.KeyEnter)
	if s.chosen.ref != "refs/remotes/origin/topic" || s.text != s.chosen.name {
		t.Fatalf("searched merge selection = %+v, display = %q", s.chosen, s.text)
	}
}

func TestGitUpdateOptionsEnterFromSegments(t *testing.T) {
	w := &Workbench{}
	selected, submits := 0, 0
	d := &formDialog{
		id: "update-options-keys", title: "Update", primary: "Apply",
		submit: func() { submits++ },
		body: func(c *ui.Context, _ *theme.Palette, d *formDialog) {
			Pills(c.Key("method"), "Method", &selected, []Pill{{Text: "Merge"}, {Text: "Rebase"}}).
				AutoFocus().OnShortcut(0, ui.KeyEnter, d.trySubmit)
		},
	}
	w.showForm(d)
	tt := ui.NewTester(func(c *ui.Context) { w.formView(c, theme.Of(c)) }, 900, 700)
	tt.Key(0, ui.KeyEnter)
	if submits != 1 {
		t.Fatalf("Enter from the segmented choice submitted %d times", submits)
	}
}
