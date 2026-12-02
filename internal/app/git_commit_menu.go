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

type gitCommitCheck struct {
	headHash   string
	details    map[string]gitx.CommitDetail
	head       []gitx.LogCommit
	onHead     map[string]int
	mergeRange bool
	resetErr   error
	err        error
}

func gitCommitHashes(commits []gitx.LogCommit, oldestFirst bool) []string {
	hashes := make([]string, len(commits))
	for i, cm := range commits {
		hashes[i] = cm.Hash
	}
	if oldestFirst {
		slices.Reverse(hashes)
	}
	return hashes
}

func (w *Workbench) gitCommitMenu(commits []gitx.LogCommit) []menuEntry {
	rs := w.gitLogRepo()
	if rs == nil {
		return nil
	}
	w.loadEditorGitHostingFor(rs)
	check := w.requestGitCommitCheck(commits)
	gen := rs.gen
	return []menuEntry{{Dynamic: func() []menuEntry {
		if !w.git.repoValid(rs, gen) || w.gitLogRepo() != rs {
			return nil
		}
		return w.gitCommitEntries(commits, check)
	}}}
}

func (w *Workbench) requestGitCommitCheck(commits []gitx.LogCommit) *gitCommitCheck {
	s := &w.git.log
	rs := w.gitLogRepo()
	if len(commits) == 0 || rs == nil || rs.repo == nil {
		return nil
	}
	hashes := gitCommitHashes(commits, false)
	key := rs.status.Head + ":" + strings.Join(hashes, ":")
	if s.menuKey == key {
		return s.menuCheck
	}
	c := &gitCommitCheck{}
	s.menuKey, s.menuCheck, s.menuAction = key, c, ""
	repo, ctx, gen, head := rs.repo, rs.ctx, rs.gen, rs.status.Head
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		result := readGitCommitCheck(ctx, repo, hashes)
		result.headHash = head
		w.updateGitLogRepo(rs, gen, func() {
			if key != s.menuKey || s.menuCheck != c {
				return
			}
			*c = result
			if c.err != nil {
				w.logf(outputGit, true, locales.OutputGitCommandFailed("log", gitMessage(c.err)))
			}
			if action := s.menuAction; action != "" {
				s.menuAction = ""
				if slices.Equal(hashes, gitCommitHashes(w.gitActionCommits(), false)) {
					w.runCheckedGitLogAction(action, commits, c)
				}
			}
		})
	}()
	return c
}

func readGitCommitCheck(ctx context.Context, repo *gitx.Repo, hashes []string) gitCommitCheck {
	r := gitCommitCheck{details: make(map[string]gitx.CommitDetail), onHead: make(map[string]int)}
	for _, hash := range hashes {
		d, err := repo.CommitDetails(ctx, hash)
		if err != nil {
			r.err = err
			return r
		}
		r.details[hash] = d
	}
	pending := make(map[string]bool, len(hashes))
	for _, hash := range hashes {
		pending[hash] = true
	}
	for skip := 0; len(pending) > 0; {
		page, err := repo.Log(ctx, gitx.LogOptions{Scope: gitx.LogHead, Skip: skip, Limit: gitHistoryPageSize})
		if err != nil {
			r.err = err
			return r
		}
		for _, cm := range page.Commits {
			if len(cm.Parents) > 1 {
				r.mergeRange = true
			}
			if pending[cm.Hash] {
				r.onHead[cm.Hash] = len(r.head)
				delete(pending, cm.Hash)
			}
			r.head = append(r.head, cm)
			if len(pending) == 0 {
				break
			}
		}
		if !page.HasMore {
			break
		}
		skip += len(page.Commits)
	}
	if len(hashes) == 1 {
		_, r.resetErr = repo.RebasePlan(ctx, hashes[0])
	}
	return r
}

func gitCommitDisable(g *gitState, check *gitCommitCheck, commits []gitx.LogCommit, action string) string {
	if g.conflicts > 0 {
		return locales.GitConflictNotice()
	}
	if g.integrationBlocked() || g.writeBlocked() {
		return locales.GitOperationInProgress()
	}
	if check == nil || check.details == nil {
		return locales.GitLogCheckingCommit()
	}
	if check.err != nil {
		return shortMessage(check.err)
	}
	for _, cm := range commits {
		d := check.details[cm.Hash]
		if action == "git.cherryPick" || action == "git.revertCommit" {
			if len(d.Parents) > 1 {
				return locales.GitLogMergeRange()
			}
			continue
		}
		if action == "git.resetToCommit" {
			if g.status.Detached || g.status.Head == "" {
				return locales.GitLogOutsideBranch()
			}
			if errors.Is(check.resetErr, gitx.ErrMergesInRange) {
				return locales.GitLogMergeRange()
			}
			if check.resetErr != nil {
				return shortMessage(check.resetErr)
			}
			continue
		}
		if _, ok := check.onHead[cm.Hash]; !ok || g.status.Detached {
			return locales.GitLogOutsideBranch()
		}
		if len(d.Parents) == 0 && (action == "git.interactiveRebase" || action == "git.squashCommit") {
			return locales.GitLogRootRebase()
		}
	}
	if action != "git.cherryPick" && action != "git.revertCommit" && action != "git.resetToCommit" && check.mergeRange {
		return locales.GitLogMergeRange()
	}
	return ""
}

func (w *Workbench) gitCommitEntries(commits []gitx.LogCommit, check *gitCommitCheck) []menuEntry {
	if len(commits) == 0 {
		return nil
	}
	g := &w.git
	cm := commits[0]
	entries := []menuEntry{
		{Icon: icons.Copy, Label: locales.GitCopyHash(), Do: func() { w.copyGitLogHashes(commits) }},
		{Icon: icons.Copy, Label: locales.GitCopyMessage(), Do: func() { w.copyGitLogMessages(commits) }},
	}
	single := len(commits) == 1
	if single {
		entries = append(entries, w.gitFileHistoryMenu(cm)...)
	}
	if single {
		entries = append(entries, w.hostingCommitEntries(cm.Hash)...)
	}
	add := func(id string, label string, icon *ui.SVG, available, danger bool, run func()) {
		reason := gitCommitDisable(g, check, commits, id)
		entries = append(entries, menuEntry{Icon: icon, Label: label, Shortcut: w.shortcut(id).Text, Action: id, Disabled: !available || reason != "", Note: reason, Danger: danger, Do: run})
	}
	entries = append(entries, menuEntry{Sep: true})
	add("git.cherryPick", locales.GitLogCherryPick(), icons.Add, true, false, func() { w.replayGitLogCommits(commits, true) })
	add("git.revertCommit", locales.GitLogRevert(), icons.Discard, true, false, func() { w.replayGitLogCommits(commits, false) })
	var legacy []menuEntry
	if single {
		legacy = w.commitRefMenuEntries(cm)
		entries = append(entries, menuEntry{Sep: true}, legacy[3], legacy[2], legacy[1])
	}
	entries = append(entries, menuEntry{Sep: true})
	add("git.resetToCommit", locales.GitLogReset(), icons.Discard, single, false, func() { w.openGitLogReset(cm, check.headHash) })
	add("git.rewordCommit", locales.GitLogReword(), icons.Edit, single, false, func() { w.rewordGitLogCommit(cm, check) })
	add("git.fixupCommit", locales.GitLogFixupTo(), icons.MergeApplyOurs, !single, false, func() { w.openGitLogCombine(commits, check, false) })
	add("git.squashCommit", locales.GitLogSquashTo(), icons.MergeApplyTheirs, !single, false, func() { w.openGitLogCombine(commits, check, true) })
	add("git.dropCommit", locales.GitLogDrop(), icons.Delete, true, true, func() { w.askDropGitLogCommits(commits, check) })
	add("git.interactiveRebase", locales.GitLogInteractive(), icons.Branch, single, false, func() { w.openGitRebaseEditor(cm, check) })
	if single {
		rs := w.gitLogRepo()
		entries = append(entries, legacy[4], menuEntry{Sep: true}, menuEntry{Icon: icons.Diff, Label: locales.GitLogCompareLocal(), Do: func() {
			w.openGitComparisonFor(rs, cm.Hash, "", cm.Short, locales.GitLogWorkingTree())
		}})
		if check != nil && check.err == nil && check.details != nil && rs != nil {
			if _, ok := check.onHead[cm.Hash]; !ok && rs.status.Head != "" {
				entries = append(entries, menuEntry{Icon: icons.Diff, Label: locales.GitLogCompareCurrent(), Do: func() {
					w.openGitComparisonFor(rs, "HEAD", cm.Hash, branchLabel(rs.status), cm.Short)
				}})
			}
		}
		if cm.IsHead && g.hasLast && !g.writeBlocked() {
			entries = append(entries, menuEntry{Sep: true}, menuEntry{Icon: icons.Discard, Label: locales.GitUndoCommitLabel(), Do: w.undoCommit})
		}
		if len(legacy) > 5 {
			entries = append(entries, menuEntry{Sep: true})
			entries = append(entries, legacy[5:]...)
		}
	}
	return entries
}

func (w *Workbench) copyGitLogHashes(commits []gitx.LogCommit) {
	if len(commits) == 0 {
		return
	}
	w.services.WriteClipboard(strings.Join(gitCommitHashes(commits, false), "\n"))
	if len(commits) == 1 {
		w.toast(locales.GitHashCopied(commits[0].Short))
	}
}

func (w *Workbench) copyGitLogMessages(commits []gitx.LogCommit) {
	rs := w.gitLogRepo()
	if rs == nil || rs.repo == nil {
		return
	}
	repo, ctx, gen := rs.repo, rs.ctx, rs.gen
	if ctx == nil {
		ctx = context.Background()
	}
	go func() {
		messages := make([]string, 0, len(commits))
		for _, cm := range commits {
			d, err := repo.CommitDetails(ctx, cm.Hash)
			if err != nil {
				w.updateGitLogRepo(rs, gen, func() {
					w.gitFailed(err, "show")
				})
				return
			}
			messages = append(messages, gitCommitMessage(d))
		}
		w.updateGitLogRepo(rs, gen, func() {
			w.services.WriteClipboard(strings.Join(messages, "\n\n"))
		})
	}()
}

func gitCommitMessage(d gitx.CommitDetail) string {
	if d.Body == "" {
		return d.Subject
	}
	return d.Subject + "\n\n" + d.Body
}

func (w *Workbench) replayGitLogCommits(commits []gitx.LogCommit, cherry bool) {
	rs := w.git.repoState
	command := "revert"
	if cherry {
		command = "cherry-pick"
	}
	hashes := gitCommitHashes(commits, cherry)
	w.startGitLogMutationFor(rs, command, func(ctx context.Context, repo *gitx.Repo) error {
		if cherry {
			return repo.CherryPick(ctx, hashes...)
		}
		return repo.Revert(ctx, hashes...)
	}, func(err error) {
		if w.git.isActiveRepoState(rs) {
			w.gitIntegrationDone(err, command, locales.GitLogRewriteDone())
		}
	})
}

func (w *Workbench) startGitLogMutation(command string, run gitMutation, done func(error)) bool {
	return w.startGitLogMutationFor(w.git.repoState, command, run, done)
}

func (w *Workbench) startGitLogMutationFor(rs *repoState, command string, run gitMutation, done func(error)) bool {
	if rs == nil {
		return false
	}
	if rs.conflicts > 0 {
		w.toast(locales.GitConflictNotice())
		return false
	}
	return w.startGitMutationFor(rs, command, true, run, done)
}

func (w *Workbench) gitLogToolbar(c *ui.Context, p *theme.Palette) {
	w.gitLogActionButton(c, p, "git.log.focusFilter", icons.Search)
	w.gitLogActionButton(c, p, "git.log.copyHash", icons.Copy)
	more := IconButton{Icon: icons.More, Label: locales.ActionMore(), Disabled: len(w.git.log.selectedCommits()) == 0}.
		Build(c.Key("git-log-actions"))
	w.popupMenu(c, p, more, popupMenuOptions{ID: "git-log-actions", At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}, func() []menuEntry {
		return w.gitCommitMenu(w.git.log.selectedCommits())
	})
}

func (w *Workbench) gitLogActionButton(c *ui.Context, p *theme.Palette, id string, icon *ui.SVG) {
	disabled, _ := w.gitActionDisabled(id)
	IconButton{Icon: icon, Label: actionName(id), Keys: w.shortcut(id), Disabled: disabled}.Build(c.Key(id)).OnClick(func() { w.run(id) })
}
