package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Licoy/huncrow/internal/gitmulti"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/locales"
)

func runMultiPushGit(t *testing.T, bin gitx.Git, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command(bin.Path, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Multi Push Test",
		"GIT_AUTHOR_EMAIL=multipush@example.test",
		"GIT_COMMITTER_NAME=Multi Push Test",
		"GIT_COMMITTER_EMAIL=multipush@example.test",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v (dir=%s): %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newRepoWithBareRemote(t *testing.T, bin gitx.Git, name string) (repo *gitx.Repo, root, bare string) {
	t.Helper()
	base := t.TempDir()
	bare = filepath.Join(base, name+".git")
	work := filepath.Join(base, name)
	runMultiPushGit(t, bin, "", "init", "--bare", "--template=", "--", bare)
	runMultiPushGit(t, bin, bare, "symbolic-ref", "HEAD", "refs/heads/main")

	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	runMultiPushGit(t, bin, work, "init", "-q", "--template=")
	runMultiPushGit(t, bin, work, "checkout", "-q", "-b", "main")
	runMultiPushGit(t, bin, work, "config", "user.name", "Multi Push Test")
	runMultiPushGit(t, bin, work, "config", "user.email", "multipush@example.test")
	runMultiPushGit(t, bin, work, "config", "commit.gpgsign", "false")
	if err := os.WriteFile(filepath.Join(work, "base.txt"), []byte("base "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runMultiPushGit(t, bin, work, "add", ".")
	runMultiPushGit(t, bin, work, "commit", "-q", "-m", "initial "+name)
	runMultiPushGit(t, bin, work, "remote", "add", "origin", bare)
	runMultiPushGit(t, bin, work, "push", "-q", "--set-upstream", "origin", "main")

	var err error
	repo, err = bin.Open(work)
	if err != nil {
		t.Fatalf("bin.Open(%s): %v", work, err)
	}
	return repo, repo.Root(), bare
}

func commitFileInRepo(t *testing.T, bin gitx.Git, root, file, content, msg string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	runMultiPushGit(t, bin, root, "add", "--", file)
	runMultiPushGit(t, bin, root, "commit", "-q", "-m", msg)
	return runMultiPushGit(t, bin, root, "rev-parse", "HEAD")
}

func TestGitMultiPushRowBuilding(t *testing.T) {
	ws := filepath.FromSlash("/ws")
	parentTarget := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: ws, Rel: ".", Initialized: true}
	otherTarget := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: filepath.Join(ws, "apps", "web"), Rel: "apps/web", Parent: ws, Initialized: true}
	subTarget := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "ui"), Rel: "libs/ui", Parent: ws, Name: "ui", Initialized: true}
	deepSubTarget := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "ui", "core"), Rel: "libs/ui/core", Parent: subTarget.Root, Name: "core", Initialized: true}
	orphanSubTarget := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "ext", "orphan"), Rel: "ext/orphan", Parent: filepath.Join(ws, "ext"), Name: "orphan", Initialized: true}

	makeRepo := func(target gitx.DiscoveredRepo, head string, loaded bool) *repoState {
		return &repoState{
			target: target,
			real:   target.Root,
			repo:   &gitx.Repo{},
			loaded: loaded,
			status: gitx.Status{Branch: "main", Head: head},
		}
	}

	rsParent := makeRepo(parentTarget, "aaaa111", true)
	rsOther := makeRepo(otherTarget, "bbbb222", true)
	rsSub := makeRepo(subTarget, "cccc333", true)
	rsDeep := makeRepo(deepSubTarget, "dddd444", true)
	rsOrphan := makeRepo(orphanSubTarget, "eeee555", true)
	rsUnloaded := makeRepo(gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: filepath.Join(ws, "unloaded"), Rel: "unloaded", Initialized: true}, "ffff666", false)

	discovered := []gitx.DiscoveredRepo{parentTarget, otherTarget, subTarget, deepSubTarget, orphanSubTarget}
	// Pass submodules out of order to verify ordering puts submodules right after their parent.
	rows := buildMultiPushRows([]*repoState{rsParent, rsOther, rsDeep, rsSub, rsOrphan, rsUnloaded}, discovered)
	if len(rows) != 5 {
		t.Fatalf("len(rows) = %d; want 5 (unloaded excluded)", len(rows))
	}

	// Expected order: parent(0), sub(1), deepSub(2), other(3), orphanSub(4)
	wantOrder := []*repoState{rsParent, rsSub, rsDeep, rsOther, rsOrphan}
	for i, want := range wantOrder {
		if rows[i].repo != want {
			t.Fatalf("row[%d] = %s; want %s", i, rows[i].name, want.displayName())
		}
	}
	if rows[0].parentIdx != -1 || rows[0].depth != 0 {
		t.Fatalf("parent row = (parentIdx=%d, depth=%d); want (-1, 0)", rows[0].parentIdx, rows[0].depth)
	}
	if rows[1].parentIdx != 0 || rows[1].subPath != "libs/ui" || rows[1].depth != 1 {
		t.Fatalf("sub row = (parentIdx=%d, subPath=%q, depth=%d); want (0, libs/ui, 1)", rows[1].parentIdx, rows[1].subPath, rows[1].depth)
	}
	if rows[2].parentIdx != 1 || rows[2].subPath != "core" || rows[2].depth != 2 {
		t.Fatalf("deepSub row = (parentIdx=%d, subPath=%q, depth=%d); want (1, core, 2)", rows[2].parentIdx, rows[2].subPath, rows[2].depth)
	}
	if rows[3].parentIdx != -1 || rows[3].depth != 0 {
		t.Fatalf("nested non-submodule row = (parentIdx=%d, depth=%d); want (-1, 0)", rows[3].parentIdx, rows[3].depth)
	}
	if rows[4].parentIdx != -1 || rows[4].depth != 0 {
		t.Fatalf("orphan submodule row = (parentIdx=%d, depth=%d); want (-1, 0)", rows[4].parentIdx, rows[4].depth)
	}

	// Verify default checking: repos with outgoing commits are checked; repos with 0 commits are unchecked and cannot be checked.
	form := &gitMultiPushForm{rows: rows, tags: "none", expanded: -1}
	for _, r := range rows {
		r.remotes = []string{"origin"}
		r.remote = "origin"
		r.target = "main"
		r.previewFor = r.previewOptions()
	}
	previews := []gitmulti.PushPreviewResult{
		{Preview: gitx.PushPreview{Remote: "origin", RemoteBranch: "main", Commits: []gitx.LogCommit{{Hash: "aaaa111", Subject: "p"}}}},
		{Preview: gitx.PushPreview{Remote: "origin", RemoteBranch: "main", Commits: []gitx.LogCommit{{Hash: "cccc333", Subject: "s"}}}},
		{Preview: gitx.PushPreview{Remote: "origin", RemoteBranch: "main"}}, // 0 commits
		{Preview: gitx.PushPreview{Remote: "origin", RemoteBranch: "main"}}, // 0 commits
		{Preview: gitx.PushPreview{Remote: "origin", RemoteBranch: "main", Commits: []gitx.LogCommit{{Hash: "eeee555", Subject: "o"}}}},
	}
	form.applyInitialPreviews(previews)

	if !rows[0].checked || !rows[1].checked || !rows[4].checked {
		t.Fatalf("rows with commits should be checked by default: [0]=%v [1]=%v [4]=%v", rows[0].checked, rows[1].checked, rows[4].checked)
	}
	if rows[2].checked || rows[3].checked {
		t.Fatalf("rows without commits should not be checked: [2]=%v [3]=%v", rows[2].checked, rows[3].checked)
	}
	if rows[2].canCheck(gitx.TagsNone) || rows[3].canCheck(gitx.TagsNone) {
		t.Fatal("rows without commits must not be checkable when tags=none")
	}
	if !form.canPush() {
		t.Fatal("expected form.canPush() == true when checked rows have commits")
	}

	// Verify Parent index remapping in buildMultiPushEntries when only a subset is checked.
	rows[1].checked = true
	rows[0].checked = true
	rows[4].checked = false
	entries, targets := buildMultiPushEntries(form)
	if len(entries) != 2 || len(targets) != 2 {
		t.Fatalf("checked entries = %d; want 2", len(entries))
	}
	if targets[0].Parent != -1 || targets[1].Parent != 0 || targets[1].Path != "libs/ui" {
		t.Fatalf("remapped targets = %+v; want parent=-1 and sub.Parent=0", targets)
	}
	// If only the submodule is checked (parent unchecked), its remapped Parent must be -1.
	rows[0].checked = false
	_, targetsOnlySub := buildMultiPushEntries(form)
	if len(targetsOnlySub) != 1 || targetsOnlySub[0].Parent != -1 {
		t.Fatalf("submodule without checked parent should have Parent=-1, got %+v", targetsOnlySub)
	}
}

func TestGitMultiPushSubmoduleConstraintsAndForceConfirm(t *testing.T) {
	ws := filepath.FromSlash("/ws")
	parentTarget := gitx.DiscoveredRepo{Kind: gitx.RepoEnclosing, Root: ws, Rel: ".", Initialized: true}
	subTarget := gitx.DiscoveredRepo{Kind: gitx.RepoSubmodule, Root: filepath.Join(ws, "libs", "sub"), Rel: "libs/sub", Parent: ws, Name: "sub", Initialized: true}

	rsParent := &repoState{target: parentTarget, real: parentTarget.Root, repo: &gitx.Repo{}, loaded: true, status: gitx.Status{Branch: "main", Head: "1111"}}
	rsSub := &repoState{target: subTarget, real: subTarget.Root, repo: &gitx.Repo{}, loaded: true, status: gitx.Status{Branch: "main", Head: "2222"}}

	rows := buildMultiPushRows([]*repoState{rsParent, rsSub}, []gitx.DiscoveredRepo{parentTarget, subTarget})
	form := &gitMultiPushForm{rows: rows, tags: "none", expanded: -1}
	for _, r := range rows {
		r.remotes = []string{"origin"}
		r.remote = "origin"
		r.target = "main"
		r.previewFor = r.previewOptions()
	}

	t.Run("NeedsChild disables push when submodule unchecked and quick-check resolves it", func(t *testing.T) {
		form.applyInitialPreviews([]gitmulti.PushPreviewResult{
			{
				Preview:    gitx.PushPreview{Remote: "origin", RemoteBranch: "main", Commits: []gitx.LogCommit{{Hash: "1111", Subject: "advance"}}},
				NeedsChild: []string{"libs/sub"},
			},
			{
				Preview: gitx.PushPreview{Remote: "origin", RemoteBranch: "main", Commits: []gitx.LogCommit{{Hash: "2222", Subject: "sub"}}},
			},
		})
		if !rows[0].checked || !rows[1].checked || !form.canPush() {
			t.Fatalf("both checked should allow push: p=%v s=%v canPush=%v", rows[0].checked, rows[1].checked, form.canPush())
		}

		// Uncheck submodule while parent remains checked.
		rows[1].checked = false
		_, missing := form.missingRequiredChildren(0)
		if !slices.Equal(missing, []string{"libs/sub"}) {
			t.Fatalf("missingRequiredChildren = %v; want [libs/sub]", missing)
		}
		if form.canPush() {
			t.Fatal("push must be disabled when parent NeedsChild is unchecked")
		}
		if !form.canCheckRequiredChildren(0) {
			t.Fatal("quick-check action should be available when required child is checkable")
		}

		// Trigger quick-check ("Check Together").
		form.checkRequiredChildren(0)
		if !rows[1].checked || !form.canPush() {
			t.Fatalf("after checkRequiredChildren: sub.checked=%v canPush=%v", rows[1].checked, form.canPush())
		}
	})

	t.Run("Unpushed prevents checking parent row", func(t *testing.T) {
		rows[0].userToggled = false
		rows[1].userToggled = false
		form.applyInitialPreviews([]gitmulti.PushPreviewResult{
			{
				Preview:  gitx.PushPreview{Remote: "origin", RemoteBranch: "main", Commits: []gitx.LogCommit{{Hash: "1111", Subject: "advance"}}},
				Unpushed: []string{"libs/sub"},
			},
			{
				Preview: gitx.PushPreview{Remote: "origin", RemoteBranch: "main"},
			},
		})
		if rows[0].canCheck(gitx.TagsNone) {
			t.Fatal("row with Unpushed submodule must not be checkable")
		}
		if rows[0].checked {
			t.Fatal("row with Unpushed submodule must not be checked")
		}
		tip := rows[0].disabledCheckTip(gitx.TagsNone)
		if !strings.Contains(tip, "libs/sub") {
			t.Fatalf("disabled tooltip = %q; want submodule path libs/sub", tip)
		}
	})

	t.Run("force push confirmation triggers once and lists protected branches", func(t *testing.T) {
		w := &Workbench{set: settings.Defaults(), git: newTestGitState(rsParent)}
		rows[0].unpushed = nil
		rows[0].needsChild = nil
		rows[0].checked = true
		rows[1].checked = true
		rows[1].target = "feature"
		rows[1].preview = gitx.PushPreview{Remote: "origin", RemoteBranch: "feature", Commits: []gitx.LogCommit{{Hash: "2222"}}}
		rows[1].previewFor = rows[1].previewOptions()
		rows[1].previewOK = true
		form.force = true
		form.form = &formDialog{id: "multi-push-dialog", open: true}
		w.form = form.form

		w.confirmMultiGitPush(form)
		if w.ask == nil || !w.ask.danger {
			t.Fatalf("expected danger confirmation dialog for force push, got %+v", w.ask)
		}
		if !strings.Contains(w.ask.body, rsParent.displayName()+" (main)") {
			t.Fatalf("force push confirmation body = %q; want protected repo %s (main)", w.ask.body, rsParent.displayName())
		}
		if strings.Contains(w.ask.body, "feature") {
			t.Fatalf("non-protected branch should not be listed as protected: %q", w.ask.body)
		}
	})
}

func TestGitMultiPushResultClassificationAndAuthOnce(t *testing.T) {
	w := newTestWorkbench(t, "")
	rsOK := &repoState{gen: 1, target: gitx.DiscoveredRepo{Root: "/ws/ok", Rel: "ok"}}
	rsRej := &repoState{gen: 2, target: gitx.DiscoveredRepo{Root: "/ws/rej", Rel: "rej"}}
	rsBlk := &repoState{gen: 3, target: gitx.DiscoveredRepo{Root: "/ws/blk", Rel: "blk"}}
	rsAuth1 := &repoState{gen: 4, target: gitx.DiscoveredRepo{Root: "/ws/auth1", Rel: "auth1"}}
	rsAuth2 := &repoState{gen: 5, target: gitx.DiscoveredRepo{Root: "/ws/auth2", Rel: "auth2"}}
	rsErr := &repoState{gen: 6, target: gitx.DiscoveredRepo{Root: "/ws/err", Rel: "err"}}

	entries := []multiPushEntry{
		{repo: rsOK, repoGen: 1, name: "ok", root: "/ws/ok"},
		{repo: rsRej, repoGen: 2, name: "rej", root: "/ws/rej", options: gitx.RemoteOptions{Remote: "origin", Branch: "main"}},
		{repo: rsBlk, repoGen: 3, name: "blk", root: "/ws/blk"},
		{repo: rsAuth1, repoGen: 4, name: "auth1", root: "/ws/auth1"},
		{repo: rsAuth2, repoGen: 5, name: "auth2", root: "/ws/auth2"},
		{repo: rsErr, repoGen: 6, name: "err", root: "/ws/err"},
	}
	results := []gitmulti.PushResult{
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "ok"}}},
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "rej"}, Err: gitx.ErrPushRejected}},
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "blk"}, Err: &gitx.SubmoduleNotPushedError{Paths: []string{"libs/sub"}}, Skipped: true}, Blocked: []string{"libs/sub"}},
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "auth1"}, Err: gitx.ErrAuthRequired}},
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "auth2"}, Err: gitx.ErrAuthRequired}},
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "err"}, Err: errors.New("gitx: remote hung up")}},
	}
	authLines := []string{"", "", "", "git push origin main", "git push origin dev", ""}

	summary := classifyMultiPushResults(entries, results, authLines)
	if summary.succeeded != 1 || summary.failed != 5 || summary.firstAuth != 3 {
		t.Fatalf("summary counts = (ok=%d fail=%d firstAuth=%d); want (1, 5, 3)", summary.succeeded, summary.failed, summary.firstAuth)
	}
	wantKinds := []multiPushOutcomeKind{
		multiPushOK, multiPushRejected, multiPushBlocked, multiPushAuthRequired, multiPushAuthRequired, multiPushFailed,
	}
	for i, want := range wantKinds {
		if summary.items[i].kind != want {
			t.Errorf("item[%d] (%s) kind = %v; want %v", i, summary.items[i].name, summary.items[i].kind, want)
		}
	}
	if !slices.Equal(summary.items[2].blocked, []string{"libs/sub"}) {
		t.Fatalf("blocked paths = %v; want [libs/sub]", summary.items[2].blocked)
	}

	w.finishMultiGitPush(entries, results, authLines)
	// Auth toast must appear exactly ONCE even though two repos returned ErrAuthRequired.
	if len(w.toasts) != 1 || w.toasts[0].Title != locales.GitAuthRequired() || w.toasts[0].Action != locales.GitRunInTerminal() {
		t.Fatalf("auth toasts = %+v; want single auth terminal toast", w.toasts)
	}
	// Result dialog must be shown because there were failures.
	if w.form == nil || w.form.id != "multi-push-result-dialog" {
		t.Fatalf("expected multi-push-result-dialog, got %+v", w.form)
	}
	// Other error must be logged to the Git output channel.
	logs := w.output.lines(outputGit)
	if len(logs) != 1 || !logs[0].err || !strings.Contains(logs[0].text, "err") || !strings.Contains(logs[0].text, "remote hung up") {
		t.Fatalf("outputGit logs = %+v; want 1 error line for 'err'", logs)
	}

	// All-succeeded push shows a single toast and no result dialog.
	w.toasts = nil
	w.form = nil
	w.finishMultiGitPush(entries[:2], []gitmulti.PushResult{
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "ok"}}},
		{Result: gitmulti.Result{Target: gitmulti.Target{Name: "rej"}}},
	}, nil)
	if w.form != nil {
		t.Fatalf("unexpected dialog on all-success push: %+v", w.form)
	}
	wantToast := locales.GitMultiPushDone(2)
	if len(w.toasts) != 1 || w.toasts[0].Title != wantToast {
		t.Fatalf("all-success toast = %+v; want %q", w.toasts, wantToast)
	}
}

func TestGitMultiPushRealPushAndPartialRejection(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}

	t.Run("pushes two repos to bare remotes and advances both", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		updates := make(chan func(), 64)
		w.updateFn = func(fn func()) { updates <- fn }
		t.Cleanup(func() { w.closeAllRepos() })

		repoA, rootA, bareA := newRepoWithBareRemote(t, bin, "repo-a")
		repoB, rootB, bareB := newRepoWithBareRemote(t, bin, "repo-b")
		headA := commitFileInRepo(t, bin, rootA, "a.txt", "new a\n", "commit a")
		headB := commitFileInRepo(t, bin, rootB, "b.txt", "new b\n", "commit b")

		targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
		targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
		rsA := w.openRepoState(targetA, repoA, rootA, rootA, ".", "repo-a")
		rsB := w.openRepoState(targetB, repoB, rootB, rootB, ".", "repo-b")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
		w.activateRepoState(rsA)

		stA, err := repoA.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		stB, err := repoB.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		w.applyStatus(rsA, statusResult{seq: 1, st: stA})
		w.applyStatus(rsB, statusResult{seq: 1, st: stB})
		drainTestUpdates(updates)

		w.openMultiPushForm(nil)
		if w.git.multiPush == nil {
			t.Fatal("multi-push form did not open")
		}
		// Wait for initial preview to finish.
		deadline := time.After(15 * time.Second)
		for w.git.multiPush.loading {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for multi-push preview")
			}
		}
		if !w.git.multiPush.canPush() {
			t.Fatalf("multi-push should be ready: rows=%+v", w.git.multiPush.rows)
		}

		entries, targets := buildMultiPushEntries(w.git.multiPush)
		w.form = nil
		w.runMultiGitPush(entries, targets)
		if !rsA.busy || !rsB.busy {
			t.Fatalf("expected both repos marked busy during push: A=%v B=%v", rsA.busy, rsB.busy)
		}
		deadline = time.After(15 * time.Second)
		for rsA.busy || rsB.busy {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for multi-push")
			}
		}
		drainTestUpdates(updates)

		if got := runMultiPushGit(t, bin, bareA, "rev-parse", "refs/heads/main"); got != headA {
			t.Fatalf("bareA main = %s; want %s", got, headA)
		}
		if got := runMultiPushGit(t, bin, bareB, "rev-parse", "refs/heads/main"); got != headB {
			t.Fatalf("bareB main = %s; want %s", got, headB)
		}
		if w.form != nil {
			t.Fatalf("unexpected dialog after clean push: %+v", w.form)
		}
		wantToast := locales.GitMultiPushDone(2)
		if len(w.toasts) == 0 || w.toasts[len(w.toasts)-1].Title != wantToast {
			t.Fatalf("toasts = %+v; want %q", w.toasts, wantToast)
		}
	})

	t.Run("one remote advanced causes rejection for that repo while the other succeeds", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		updates := make(chan func(), 64)
		w.updateFn = func(fn func()) { updates <- fn }
		t.Cleanup(func() { w.closeAllRepos() })

		repoA, rootA, bareA := newRepoWithBareRemote(t, bin, "repo-rej")
		repoB, rootB, bareB := newRepoWithBareRemote(t, bin, "repo-ok")

		// Advance bareA via a separate clone so repoA's push will be rejected.
		otherClone := filepath.Join(t.TempDir(), "other")
		runMultiPushGit(t, bin, "", "clone", "-q", bareA, otherClone)
		runMultiPushGit(t, bin, otherClone, "config", "user.name", "Other")
		runMultiPushGit(t, bin, otherClone, "config", "user.email", "other@example.test")
		runMultiPushGit(t, bin, otherClone, "config", "commit.gpgsign", "false")
		remoteHeadA := commitFileInRepo(t, bin, otherClone, "remote.txt", "from remote\n", "remote advance")
		runMultiPushGit(t, bin, otherClone, "push", "-q", "origin", "main")

		commitFileInRepo(t, bin, rootA, "local.txt", "local conflict\n", "local a")
		headB := commitFileInRepo(t, bin, rootB, "b.txt", "local b\n", "local b")

		targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-rej", Initialized: true}
		targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-ok", Initialized: true}
		rsA := w.openRepoState(targetA, repoA, rootA, rootA, ".", "repo-rej")
		rsB := w.openRepoState(targetB, repoB, rootB, rootB, ".", "repo-ok")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB}}
		w.activateRepoState(rsA)

		stA, err := repoA.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		stB, err := repoB.Status(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		w.applyStatus(rsA, statusResult{seq: 1, st: stA})
		w.applyStatus(rsB, statusResult{seq: 1, st: stB})
		drainTestUpdates(updates)

		entries := []multiPushEntry{
			{repo: rsA, repoGen: rsA.gen, gitRepo: repoA, repoCtx: rsA.ctx, name: "repo-rej", root: rootA, options: gitx.RemoteOptions{Remote: "origin", Source: "refs/heads/main", Branch: "main"}, parentIdx: -1},
			{repo: rsB, repoGen: rsB.gen, gitRepo: repoB, repoCtx: rsB.ctx, name: "repo-ok", root: rootB, options: gitx.RemoteOptions{Remote: "origin", Source: "refs/heads/main", Branch: "main"}, parentIdx: -1},
		}
		targets := []gitmulti.PushTarget{
			{Target: gitmulti.Target{Repo: repoA, Name: "repo-rej"}, Options: entries[0].options, Parent: -1},
			{Target: gitmulti.Target{Repo: repoB, Name: "repo-ok"}, Options: entries[1].options, Parent: -1},
		}

		w.runMultiGitPush(entries, targets)
		deadline := time.After(15 * time.Second)
		for rsA.busy || rsB.busy {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for partial push")
			}
		}
		drainTestUpdates(updates)

		// bareA stays at remoteHeadA (rejected), bareB advanced to headB (succeeded).
		if got := runMultiPushGit(t, bin, bareA, "rev-parse", "refs/heads/main"); got != remoteHeadA {
			t.Fatalf("bareA main = %s; want unchanged %s", got, remoteHeadA)
		}
		if got := runMultiPushGit(t, bin, bareB, "rev-parse", "refs/heads/main"); got != headB {
			t.Fatalf("bareB main = %s; want %s", got, headB)
		}
		if w.form == nil || w.form.id != "multi-push-result-dialog" {
			t.Fatalf("expected result dialog on partial rejection, got %+v", w.form)
		}
	})
}

func TestGitUpdateMultiPlanAndSummary(t *testing.T) {
	makeRepo := func(name string, loaded, detached bool, branch, upstream string, busy bool) *repoState {
		return &repoState{
			target: gitx.DiscoveredRepo{Root: "/ws/" + name, Rel: name},
			real:   "/ws/" + name,
			repo:   &gitx.Repo{},
			loaded: loaded,
			busy:   busy,
			status: gitx.Status{Detached: detached, Branch: branch, Upstream: upstream},
		}
	}

	rsOK := makeRepo("app", true, false, "main", "origin/main", false)
	rsDetached := makeRepo("detached", true, true, "", "", false)
	rsNoUp := makeRepo("local-only", true, false, "feat", "", false)
	rsBusy := makeRepo("busy", true, false, "main", "origin/main", true)
	rsUnloaded := makeRepo("loading", false, false, "", "", false)

	plan := planMultiUpdate([]*repoState{rsOK, rsDetached, rsNoUp, rsBusy, rsUnloaded})
	if len(plan.targets) != 1 || plan.targets[0] != rsOK {
		t.Fatalf("plan.targets = %+v; want [app]", plan.targets)
	}
	if len(plan.skipped) != 4 {
		t.Fatalf("plan.skipped len = %d; want 4", len(plan.skipped))
	}
	wantReasons := map[string]updateSkipReason{
		"detached":   updateSkipDetached,
		"local-only": updateSkipNoUpstream,
		"busy":       updateSkipBusy,
		"loading":    updateSkipNotLoaded,
	}
	for _, s := range plan.skipped {
		if wantReasons[s.name] != s.reason {
			t.Errorf("skipped[%s].reason = %v; want %v", s.name, s.reason, wantReasons[s.name])
		}
	}

	t.Run("all up to date summary", func(t *testing.T) {
		sum := summarizeMultiUpdate(
			[]multiRemoteEntry{{name: "a"}, {name: "b"}},
			nil,
			[]gitmulti.UpdateResult{
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "a"}}, Range: gitx.UpdateResult{Before: "111", After: "111"}},
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "b"}}, Range: gitx.UpdateResult{Before: "222", After: "222"}},
			},
			[]int{0, 0},
			[]error{nil, nil},
			nil,
		)
		if got := formatMultiUpdateToast(sum); got != locales.GitMultiUpdateAllUpToDate() {
			t.Fatalf("up-to-date toast = %q; want %q", got, locales.GitMultiUpdateAllUpToDate())
		}
	})

	t.Run("updated with commits, skipped, and partial failure summary", func(t *testing.T) {
		sum := summarizeMultiUpdate(
			[]multiRemoteEntry{{name: "a"}, {name: "b"}, {name: "lib"}},
			[]multiUpdateSkipped{{name: "detached", reason: updateSkipDetached}},
			[]gitmulti.UpdateResult{
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "a"}}, Range: gitx.UpdateResult{Before: "111", After: "112"}},
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "b"}}, Range: gitx.UpdateResult{Before: "222", After: "223"}},
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "lib"}, Err: &gitx.LocalChangesError{Files: []string{"x.go"}}}},
			},
			[]int{2, 3, 0},
			[]error{nil, nil, nil},
			nil,
		)
		got := formatMultiUpdateToast(sum)
		want := strings.Join([]string{
			locales.GitMultiUpdateSummaryUpdatedCount(2, 5),
			locales.GitMultiUpdateSummarySkipped(1),
			locales.GitMultiUpdateSummaryFailed("lib"),
		}, locales.GitMultiSummaryJoin())
		if got != want {
			t.Fatalf("mixed update toast = %q; want %q", got, want)
		}
	})

	t.Run("conflicts and auth errors logged and prompted once", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		rsConf := &repoState{gen: 1, target: gitx.DiscoveredRepo{Root: "/ws/conf", Rel: "conf"}}
		rsAuth1 := &repoState{gen: 2, target: gitx.DiscoveredRepo{Root: "/ws/a1", Rel: "a1"}}
		rsAuth2 := &repoState{gen: 3, target: gitx.DiscoveredRepo{Root: "/ws/a2", Rel: "a2"}}

		// Two auth failures produce ONE summary toast with terminal action.
		entries := []multiRemoteEntry{
			{repo: rsAuth1, repoGen: 2, name: "a1", root: "/ws/a1"},
			{repo: rsAuth2, repoGen: 3, name: "a2", root: "/ws/a2"},
		}
		w.finishMultiGitUpdate(
			entries,
			nil,
			[]gitmulti.UpdateResult{
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "a1"}, Err: gitx.ErrAuthRequired}},
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "a2"}, Err: gitx.ErrAuthRequired}},
			},
			[]int{0, 0},
			[]error{nil, nil},
			[]string{"git fetch origin", "git fetch origin"},
		)
		if len(w.toasts) != 1 || w.toasts[0].Action != locales.GitRunInTerminal() ||
			!strings.Contains(w.toasts[0].Title, "a1") || !strings.Contains(w.toasts[0].Title, "a2") {
			t.Fatalf("auth update toasts = %+v; want single toast listing a1, a2 with terminal action", w.toasts)
		}

		// Conflict failure produces ONE summary toast with View Conflicts action and Git output log.
		w.toasts = nil
		w.finishMultiGitUpdate(
			[]multiRemoteEntry{{repo: rsConf, repoGen: 1, name: "conf", root: "/ws/conf"}},
			nil,
			[]gitmulti.UpdateResult{
				{Result: gitmulti.Result{Target: gitmulti.Target{Name: "conf"}, Err: gitx.ErrConflicts}},
			},
			[]int{0},
			[]error{nil},
			nil,
		)
		if len(w.toasts) != 1 || w.toasts[0].Action != locales.GitViewConflicts() || !strings.Contains(w.toasts[0].Title, "conf") {
			t.Fatalf("conflict update toasts = %+v; want single toast with View Conflicts", w.toasts)
		}
		logs := w.output.lines(outputGit)
		foundConf := false
		for _, l := range logs {
			if l.err && strings.Contains(l.text, "conf") {
				foundConf = true
				break
			}
		}
		if !foundConf {
			t.Fatalf("expected outputGit error line for 'conf', got %+v", logs)
		}
	})

	t.Run("real multi-repo update advances updated repo and skips detached repo", func(t *testing.T) {
		bin, err := gitx.Detect(os.Environ(), "")
		if err != nil {
			t.Skip(err)
		}
		w := newTestWorkbench(t, "")
		updates := make(chan func(), 64)
		w.updateFn = func(fn func()) { updates <- fn }
		t.Cleanup(func() { w.closeAllRepos() })

		repoUpd, rootUpd, bareUpd := newRepoWithBareRemote(t, bin, "upd")
		repoSame, rootSame, _ := newRepoWithBareRemote(t, bin, "same")
		repoDet, rootDet, _ := newRepoWithBareRemote(t, bin, "det")
		runMultiPushGit(t, bin, rootDet, "checkout", "-q", "--detach", "HEAD")

		// Push 2 new commits to bareUpd from another clone.
		other := filepath.Join(t.TempDir(), "other-upd")
		runMultiPushGit(t, bin, "", "clone", "-q", bareUpd, other)
		runMultiPushGit(t, bin, other, "config", "user.name", "Other")
		runMultiPushGit(t, bin, other, "config", "user.email", "other@example.test")
		runMultiPushGit(t, bin, other, "config", "commit.gpgsign", "false")
		commitFileInRepo(t, bin, other, "u1.txt", "1\n", "remote 1")
		wantHead := commitFileInRepo(t, bin, other, "u2.txt", "2\n", "remote 2")
		runMultiPushGit(t, bin, other, "push", "-q", "origin", "main")

		targetUpd := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootUpd, Rel: "upd", Initialized: true}
		targetSame := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootSame, Rel: "same", Initialized: true}
		targetDet := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootDet, Rel: "det", Initialized: true}
		rsUpd := w.openRepoState(targetUpd, repoUpd, rootUpd, rootUpd, ".", "upd")
		rsSame := w.openRepoState(targetSame, repoSame, rootSame, rootSame, ".", "same")
		rsDet := w.openRepoState(targetDet, repoDet, rootDet, rootDet, ".", "det")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetUpd, targetSame, targetDet}}
		w.activateRepoState(rsUpd)

		for _, rs := range []*repoState{rsUpd, rsSame, rsDet} {
			st, err := rs.repo.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			w.applyStatus(rs, statusResult{seq: 1, st: st})
		}
		drainTestUpdates(updates)

		w.updateGit(false)
		deadline := time.After(15 * time.Second)
		for rsUpd.busy || rsSame.busy {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for multi-repo update")
			}
		}
		drainTestUpdates(updates)

		if rsUpd.status.Head != wantHead {
			t.Fatalf("rsUpd HEAD = %q; want %q", rsUpd.status.Head, wantHead)
		}
		wantToast := strings.Join([]string{
			locales.GitMultiUpdateSummaryUpdatedCount(1, 2),
			locales.GitMultiUpdateSummarySkipped(1),
		}, locales.GitMultiSummaryJoin())
		if len(w.toasts) == 0 || w.toasts[len(w.toasts)-1].Title != wantToast {
			t.Fatalf("real multi-update toasts = %+v; want %q", w.toasts, wantToast)
		}
	})
}

func TestGitMultiPushFetchSummaryAndRealPartialFailure(t *testing.T) {
	t.Run("partial failure fetch summary and single auth prompt", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		entries := []multiRemoteEntry{
			{name: "app"},
			{name: "ui"},
			{name: "lib"},
			{name: "secret"},
		}
		results := gitmulti.Results{
			{Target: gitmulti.Target{Name: "app"}},
			{Target: gitmulti.Target{Name: "ui"}},
			{Target: gitmulti.Target{Name: "lib"}, Err: errors.New("gitx: could not read from remote")},
			{Target: gitmulti.Target{Name: "secret"}, Err: gitx.ErrAuthRequired},
		}
		authLines := []string{"", "", "", "git fetch"}

		w.finishMultiGitFetch(entries, results, authLines)
		wantToast := locales.GitMultiFetchPartial(2, "lib, secret")
		if len(w.toasts) != 1 || w.toasts[0].Title != wantToast || w.toasts[0].Action != locales.GitRunInTerminal() {
			t.Fatalf("fetch partial toasts = %+v; want %q with terminal action", w.toasts, wantToast)
		}
		logs := w.output.lines(outputGit)
		if len(logs) != 2 || !logs[0].err || !strings.Contains(logs[0].text, "lib") || !strings.Contains(logs[1].text, "secret") {
			t.Fatalf("fetch outputGit logs = %+v; want 2 error lines", logs)
		}
	})

	t.Run("real multi-repo fetch with one broken remote", func(t *testing.T) {
		bin, err := gitx.Detect(os.Environ(), "")
		if err != nil {
			t.Skip(err)
		}
		w := newTestWorkbench(t, "")
		updates := make(chan func(), 64)
		w.updateFn = func(fn func()) { updates <- fn }
		t.Cleanup(func() { w.closeAllRepos() })

		repoGood, rootGood, _ := newRepoWithBareRemote(t, bin, "good")
		repoBad, rootBad, _ := newRepoWithBareRemote(t, bin, "bad")
		runMultiPushGit(t, bin, rootBad, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "does-not-exist.git"))

		targetGood := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootGood, Rel: "good", Initialized: true}
		targetBad := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootBad, Rel: "bad", Initialized: true}
		rsGood := w.openRepoState(targetGood, repoGood, rootGood, rootGood, ".", "good")
		rsBad := w.openRepoState(targetBad, repoBad, rootBad, rootBad, ".", "bad")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetGood, targetBad}}
		w.activateRepoState(rsGood)

		w.fetchGit()
		deadline := time.After(15 * time.Second)
		for rsGood.busy || rsBad.busy {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for multi-repo fetch")
			}
		}
		drainTestUpdates(updates)

		want := locales.GitMultiFetchPartial(1, rsBad.displayName())
		if len(w.toasts) == 0 || w.toasts[len(w.toasts)-1].Title != want {
			t.Fatalf("real multi-fetch toasts = %+v; want %q", w.toasts, want)
		}
	})
}

func TestGitMultiPushCommitAndPush(t *testing.T) {
	bin, err := gitx.Detect(os.Environ(), "")
	if err != nil {
		t.Skip(err)
	}

	t.Run("full multi-repo commit opens push dialog pre-checking only committed repos", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		updates := make(chan func(), 64)
		w.updateFn = func(fn func()) { updates <- fn }
		t.Cleanup(func() { w.closeAllRepos() })

		repoA, rootA, _ := newRepoWithBareRemote(t, bin, "repo-a")
		repoB, rootB, _ := newRepoWithBareRemote(t, bin, "repo-b")
		repoC, rootC, _ := newRepoWithBareRemote(t, bin, "repo-c")

		// repoC already has an unpushed commit, but has NO working-tree changes to commit now.
		commitFileInRepo(t, bin, rootC, "c.txt", "ahead c\n", "unpushed c")

		// Stage changes in repoA and repoB only.
		if err := os.WriteFile(filepath.Join(rootA, "a.txt"), []byte("change a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(rootB, "b.txt"), []byte("change b\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := repoA.Stage(t.Context(), "a.txt"); err != nil {
			t.Fatal(err)
		}
		if err := repoB.Stage(t.Context(), "b.txt"); err != nil {
			t.Fatal(err)
		}

		targetA := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootA, Rel: "repo-a", Initialized: true}
		targetB := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootB, Rel: "repo-b", Initialized: true}
		targetC := gitx.DiscoveredRepo{Kind: gitx.RepoNested, Root: rootC, Rel: "repo-c", Initialized: true}
		rsA := w.openRepoState(targetA, repoA, rootA, rootA, ".", "repo-a")
		rsB := w.openRepoState(targetB, repoB, rootB, rootB, ".", "repo-b")
		rsC := w.openRepoState(targetC, repoC, rootC, rootC, ".", "repo-c")
		w.git.discovery = gitx.Discovery{Repos: []gitx.DiscoveredRepo{targetA, targetB, targetC}}
		w.activateRepoState(rsA)

		for _, rs := range []*repoState{rsA, rsB, rsC} {
			st, err := rs.repo.Status(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			w.applyStatus(rs, statusResult{seq: 1, st: st})
		}
		drainTestUpdates(updates)

		w.git.commitEditor.loaded = true
		w.git.msg = "feat: commit and push multi"
		w.commit(commitAndPush)

		deadline := time.After(15 * time.Second)
		for rsA.busy || rsB.busy {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for multi commit-and-push")
			}
		}
		drainTestUpdates(updates)

		if w.form == nil || w.form.id != "multi-push-dialog" || w.git.multiPush == nil {
			t.Fatalf("expected multi-push-dialog to open after commit-and-push, got form=%+v", w.form)
		}
		deadline = time.After(15 * time.Second)
		for w.git.multiPush.loading {
			select {
			case fn := <-updates:
				fn()
			case <-deadline:
				t.Fatal("timed out waiting for multi-push preview after commit")
			}
		}

		checkedByRepo := map[*repoState]bool{}
		commitsByRepo := map[*repoState]int{}
		for _, row := range w.git.multiPush.rows {
			checkedByRepo[row.repo] = row.checked
			commitsByRepo[row.repo] = len(row.preview.Commits)
		}
		if commitsByRepo[rsC] == 0 {
			t.Fatal("expected repoC to have an outgoing commit in preview")
		}
		if !checkedByRepo[rsA] || !checkedByRepo[rsB] {
			t.Fatalf("committed repos should be pre-checked: A=%v B=%v", checkedByRepo[rsA], checkedByRepo[rsB])
		}
		if checkedByRepo[rsC] {
			t.Fatal("uncommitted repoC must NOT be pre-checked even though it has outgoing commits")
		}
	})

	t.Run("partial commit failure does not open push dialog", func(t *testing.T) {
		w := newTestWorkbench(t, "")
		rsA := &repoState{gen: 1, target: gitx.DiscoveredRepo{Root: "/ws/a", Rel: "a"}, repo: &gitx.Repo{}, loaded: true}
		rsB := &repoState{gen: 2, target: gitx.DiscoveredRepo{Root: "/ws/b", Rel: "b"}, repo: &gitx.Repo{}, loaded: true}
		w.git.repos[rsA.key()] = rsA
		w.git.repos[rsB.key()] = rsB
		w.activateRepoState(rsA)

		req := multiCommitRequest{
			targets: []commitTarget{{repo: rsA, name: "a", gen: 1}, {repo: rsB, name: "b", gen: 2}},
			message: "feat: partial",
			mode:    commitAndPush,
		}
		results := gitmulti.Results{
			{Target: gitmulti.Target{Name: "a"}},
			{Target: gitmulti.Target{Name: "b"}, Err: errors.New("gitx: hook rejected")},
		}
		w.finishMultiCommit(req, results, commitOutcome{})
		if w.form != nil {
			t.Fatalf("partial commit failure must not open push dialog, got %+v", w.form)
		}
		if len(w.toasts) != 1 || !strings.Contains(w.toasts[0].Title, "b") {
			t.Fatalf("partial failure toast = %+v; want failed repo 'b'", w.toasts)
		}
	})
}

func TestGitMultiPushFailureLineDropsProgress(t *testing.T) {
	err := errors.New("Enumerating objects: 5, done.\nWriting objects: 100% (3/3)\nremote: error: refusing to update checked out branch: refs/heads/main\nTo /tmp/x\n ! [remote rejected] main -> main (branch is currently checked out)\nerror: failed to push some refs to '/tmp/x'")
	want := "remote: error: refusing to update checked out branch: refs/heads/main ! [remote rejected] main -> main (branch is currently checked out) error: failed to push some refs to '/tmp/x'"
	if got := gitFailureLine(err); got != want {
		t.Fatalf("gitFailureLine = %q", got)
	}
	if got := gitFailureLine(errors.New("Counting objects: 1\nsomething odd")); got != "something odd" {
		t.Fatalf("fallback = %q", got)
	}
}
