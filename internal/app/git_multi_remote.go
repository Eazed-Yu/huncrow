package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitmulti"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

const multiRemoteConcurrency = 2

type updateSkipReason int

const (
	updateSkipNone updateSkipReason = iota
	updateSkipDetached
	updateSkipNoUpstream
	updateSkipBusy
	updateSkipNotLoaded
)

func multiUpdateSkipReasonText(reason updateSkipReason) string {
	switch reason {
	case updateSkipDetached:
		return locales.GitMultiUpdateSkipDetached()
	case updateSkipNoUpstream:
		return locales.GitMultiUpdateSkipNoUpstream()
	case updateSkipBusy:
		return locales.GitMultiUpdateSkipBusy()
	case updateSkipNotLoaded:
		return locales.GitMultiUpdateSkipNotLoaded()
	default:
		return ""
	}
}

type multiUpdateSkipped struct {
	repo   *repoState
	name   string
	reason updateSkipReason
}

type multiUpdatePlan struct {
	targets []*repoState
	skipped []multiUpdateSkipped
}

// planMultiUpdate partitions open repositories into update targets (loaded,
// not busy/blocked, on a branch with an upstream) and skipped repositories
// with their reasons.
func planMultiUpdate(repos []*repoState) multiUpdatePlan {
	var plan multiUpdatePlan
	for _, rs := range repos {
		if rs == nil || rs.closed || rs.repo == nil {
			continue
		}
		name := rs.displayName()
		switch {
		case !rs.loaded:
			plan.skipped = append(plan.skipped, multiUpdateSkipped{repo: rs, name: name, reason: updateSkipNotLoaded})
		case rs.writeBlocked() || rs.integrationBlocked():
			plan.skipped = append(plan.skipped, multiUpdateSkipped{repo: rs, name: name, reason: updateSkipBusy})
		case rs.status.Detached || rs.status.Branch == "":
			plan.skipped = append(plan.skipped, multiUpdateSkipped{repo: rs, name: name, reason: updateSkipDetached})
		case rs.status.Upstream == "":
			plan.skipped = append(plan.skipped, multiUpdateSkipped{repo: rs, name: name, reason: updateSkipNoUpstream})
		default:
			plan.targets = append(plan.targets, rs)
		}
	}
	return plan
}

type multiRemoteEntry struct {
	repo     *repoState
	repoGen  uint64
	gitRepo  *gitx.Repo
	repoCtx  context.Context
	name     string
	root     string
	upstream string
}

type multiUpdateFailedItem struct {
	repo *repoState
	name string
	err  error
}

type multiUpdateConflicted struct {
	repo    *repoState
	repoGen uint64
}

type multiUpdateSummary struct {
	updatedRepos   int
	upToDateRepos  int
	totalCommits   int
	hasCommitCount bool
	countOverflow  bool
	skipped        []multiUpdateSkipped
	failed         []multiUpdateFailedItem
	conflicted     []multiUpdateConflicted
	firstAuth      int
	firstAuthLine  string
	canceled       int
}

func summarizeMultiUpdate(
	entries []multiRemoteEntry,
	skipped []multiUpdateSkipped,
	updates []gitmulti.UpdateResult,
	counts []int,
	countErrs []error,
	authLines []string,
) multiUpdateSummary {
	sum := multiUpdateSummary{
		skipped:   skipped,
		firstAuth: -1,
	}
	for i, u := range updates {
		name := u.Target.Name
		var rs *repoState
		var gen uint64
		if i < len(entries) {
			rs = entries[i].repo
			gen = entries[i].repoGen
			if name == "" {
				name = entries[i].name
			}
		}
		if u.Err != nil {
			if errors.Is(u.Err, context.Canceled) {
				sum.canceled++
				continue
			}
			sum.failed = append(sum.failed, multiUpdateFailedItem{repo: rs, name: name, err: u.Err})
			if errors.Is(u.Err, gitx.ErrConflicts) || errors.Is(u.Err, gitx.ErrStashConflict) {
				if rs != nil {
					sum.conflicted = append(sum.conflicted, multiUpdateConflicted{repo: rs, repoGen: gen})
				}
			}
			if errors.Is(u.Err, gitx.ErrAuthRequired) && sum.firstAuth < 0 {
				sum.firstAuth = i
				if i < len(authLines) {
					sum.firstAuthLine = authLines[i]
				}
			}
			continue
		}
		if u.Range.Before != "" && u.Range.After != "" && u.Range.Before != u.Range.After {
			sum.updatedRepos++
			var cErr error
			if i < len(countErrs) {
				cErr = countErrs[i]
			}
			if cErr == nil && i < len(counts) {
				sum.hasCommitCount = true
				c := counts[i]
				if c > gitUpdateCountLimit {
					sum.countOverflow = true
					c = gitUpdateCountLimit
				}
				sum.totalCommits += c
				if sum.totalCommits > gitUpdateCountLimit {
					sum.countOverflow = true
					sum.totalCommits = gitUpdateCountLimit
				}
			}
		} else {
			sum.upToDateRepos++
		}
	}
	return sum
}

func formatMultiUpdateToast(sum multiUpdateSummary) string {
	if sum.updatedRepos == 0 && len(sum.failed) == 0 && len(sum.skipped) == 0 {
		if sum.upToDateRepos > 0 {
			return locales.GitMultiUpdateAllUpToDate()
		}
		return ""
	}
	if sum.updatedRepos == 0 && sum.upToDateRepos == 0 && len(sum.failed) == 0 && len(sum.skipped) > 0 {
		details := make([]string, len(sum.skipped))
		for i, s := range sum.skipped {
			details[i] = locales.GitRemoteRepoProgress(s.name, multiUpdateSkipReasonText(s.reason))
		}
		return locales.GitMultiUpdateSummarySkippedOnly(len(sum.skipped), strings.Join(details, ", "))
	}
	failedNames := make([]string, len(sum.failed))
	for i, f := range sum.failed {
		failedNames[i] = f.name
	}
	if sum.updatedRepos == 0 && sum.upToDateRepos == 0 && len(sum.skipped) == 0 && len(sum.failed) > 0 {
		return locales.GitMultiUpdateFailedOnly(strings.Join(failedNames, ", "))
	}

	var parts []string
	switch {
	case sum.updatedRepos > 0:
		switch {
		case sum.countOverflow:
			parts = append(parts, locales.GitMultiUpdateSummaryUpdatedMore(sum.updatedRepos, gitUpdateCountLimit))
		case sum.hasCommitCount:
			parts = append(parts, locales.GitMultiUpdateSummaryUpdatedCount(sum.updatedRepos, sum.totalCommits))
		default:
			parts = append(parts, locales.GitMultiUpdateSummaryUpdatedPlain(sum.updatedRepos))
		}
	case sum.upToDateRepos > 0:
		parts = append(parts, locales.GitMultiUpdateUpToDate())
	}
	if len(sum.skipped) > 0 {
		parts = append(parts, locales.GitMultiUpdateSummarySkipped(len(sum.skipped)))
	}
	if len(sum.failed) > 0 {
		parts = append(parts, locales.GitMultiUpdateSummaryFailed(strings.Join(failedNames, ", ")))
	}
	return strings.Join(parts, locales.GitMultiSummaryJoin())
}

func (w *Workbench) openMultiUpdateForm() {
	options := gitUpdateOptions(w.set)
	method, auto, skip := int(options.Method), options.AutoStash, w.git.skipUpdateDialog
	remember := false
	d := &formDialog{id: "multi-update-dialog", title: locales.GitUpdateTitle(), primary: locales.GitUpdateAction()}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		Pills(c.Key("update-method"), locales.GitUpdateMethodLabel(), &method, []Pill{
			{Text: locales.GitUpdateMerge()},
			{Text: locales.GitUpdateRebase()},
			{Text: locales.GitUpdateFF()},
		}).AutoFocus().OnShortcut(0, ui.KeyEnter, d.trySubmit)
		d.check(c.Key("update-auto-stash"), p, locales.GitUpdateAutoStash(), &auto, false)
		d.check(c.Key("update-remember"), p, locales.GitUpdateRemember(), &remember, false)
		d.check(c.Key("update-skip-dialog"), p, locales.GitUpdateSkipDialog(), &skip, false)
	}
	d.submit = func() {
		selected := gitx.UpdateOptions{Method: gitx.UpdateMethod(method), AutoStash: auto}
		w.git.skipUpdateDialog = skip
		if remember {
			storeGitUpdateOptions(&w.set, selected)
			w.commitSettings()
		}
		w.form = nil
		w.runMultiGitUpdate(selected)
	}
	w.showForm(d)
}

func (w *Workbench) runMultiGitUpdate(o gitx.UpdateOptions) {
	plan := planMultiUpdate(w.git.orderedOpenRepos())
	for _, s := range plan.skipped {
		w.logf(outputGit, false, locales.OutputGitRepoUpdateSkipped(s.name, multiUpdateSkipReasonText(s.reason)))
	}
	if len(plan.targets) == 0 {
		if msg := formatMultiUpdateToast(multiUpdateSummary{skipped: plan.skipped, firstAuth: -1}); msg != "" {
			w.toast(msg)
		}
		return
	}

	parentCtx := w.trust.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	batchCtx, cancel := context.WithCancel(parentCtx)
	op := &remoteOp{kind: remoteUpdate, cancel: cancel}

	entries := make([]multiRemoteEntry, len(plan.targets))
	gitTargets := make([]gitmulti.Target, len(plan.targets))
	resumes := make([]func(), len(plan.targets))
	for i, rs := range plan.targets {
		rs.busy = true
		rs.remote = op
		resumes[i] = rs.autoFetch.pauseWrite()
		entries[i] = multiRemoteEntry{
			repo:     rs,
			repoGen:  rs.gen,
			gitRepo:  rs.repo,
			repoCtx:  rs.ctx,
			name:     rs.displayName(),
			root:     rs.repo.Root(),
			upstream: rs.status.Upstream,
		}
		gitTargets[i] = gitmulti.Target{Repo: rs.repo, Name: entries[i].name}
	}
	w.showView(viewGit)
	w.logf(outputGit, false, locales.OutputGitCommand("update"))

	shell := w.goos
	var lastProgress time.Time
	var lastRepo string
	progress := func(t gitmulti.Target, line string) {
		now := time.Now()
		if t.Name == lastRepo && now.Sub(lastProgress) < progressInterval {
			return
		}
		lastProgress, lastRepo = now, t.Name
		name := t.Name
		w.updateLive(func() {
			if line == "" {
				op.progress = locales.GitRemoteRepoProgress(name, locales.GitUpdating())
			} else {
				op.progress = locales.GitRemoteRepoProgress(name, line)
			}
		})
	}

	skipped := plan.skipped
	go func() {
		defer cancel()
		defer func() {
			for _, resume := range resumes {
				if resume != nil {
					resume()
				}
			}
		}()
		updates := gitmulti.Update(batchCtx, gitTargets, o, multiRemoteConcurrency, progress)
		counts := make([]int, len(entries))
		countErrs := make([]error, len(entries))
		authLines := make([]string, len(entries))
		for i, u := range updates {
			e := entries[i]
			if e.gitRepo == nil {
				continue
			}
			if errors.Is(u.Err, gitx.ErrAuthRequired) {
				if remotes, readErr := e.gitRepo.Remotes(parentCtx); readErr == nil {
					remote, _ := splitRemoteBranch(e.upstream, remotes)
					authLines[i] = shellLine(e.gitRepo.CommandLine("fetch", gitx.RemoteOptions{Remote: remote}), shell)
				}
			}
			if u.Err == nil && u.Range.Before != "" && u.Range.After != "" && u.Range.Before != u.Range.After {
				compared, err := e.gitRepo.CompareRefs(parentCtx, u.Range.Before, u.Range.After, gitUpdateCountLimit+1)
				counts[i], countErrs[i] = len(compared.OnlyB), err
			}
		}
		statuses := make([]statusResult, len(entries))
		for i, e := range entries {
			if e.gitRepo != nil && e.repoCtx != nil && e.repoCtx.Err() == nil {
				statuses[i] = e.repo.read(e.repoCtx, e.gitRepo)
			}
		}
		w.update(func() {
			for i, e := range entries {
				if w.git.repoValid(e.repo, e.repoGen) {
					e.repo.busy = false
					if e.repo.remote == op {
						e.repo.remote = nil
					}
					e.repo.historyDirty.Store(true)
					if statuses[i].seq != 0 {
						w.applyStatus(e.repo, statuses[i])
					} else if e.repo.sched != nil {
						e.repo.sched.GitDirChanged()
					}
				}
			}
			w.finishMultiGitUpdate(entries, skipped, updates, counts, countErrs, authLines)
		})
	}()
}

func (w *Workbench) finishMultiGitUpdate(
	entries []multiRemoteEntry,
	skipped []multiUpdateSkipped,
	updates []gitmulti.UpdateResult,
	counts []int,
	countErrs []error,
	authLines []string,
) {
	sum := summarizeMultiUpdate(entries, skipped, updates, counts, countErrs, authLines)
	for i, cErr := range countErrs {
		if cErr != nil && !errors.Is(cErr, context.Canceled) && i < len(entries) {
			w.logf(outputGit, true, locales.OutputGitRepoCommandFailed(entries[i].name, "compare", gitMessage(cErr)))
		}
	}
	for _, f := range sum.failed {
		if f.err != nil {
			w.logf(outputGit, true, locales.OutputGitRepoCommandFailed(f.name, "update", gitMessage(f.err)))
		}
	}
	msg := formatMultiUpdateToast(sum)
	if msg == "" {
		return
	}
	if sum.firstAuth >= 0 && sum.firstAuth < len(entries) && strings.TrimSpace(sum.firstAuthLine) != "" {
		auth := entries[sum.firstAuth]
		line := sum.firstAuthLine
		w.toastAction(msg, locales.GitRunInTerminal(), func() {
			if w.git.repoValid(auth.repo, auth.repoGen) {
				w.runInTerminal(auth.root, line)
			}
		})
		return
	}
	if len(sum.conflicted) > 0 {
		first := sum.conflicted[0]
		w.toastAction(msg, locales.GitViewConflicts(), func() {
			if w.git.repoValid(first.repo, first.repoGen) {
				w.openGitConflictsFor(first.repo, nil)
			}
		})
		return
	}
	w.toast(msg)
}

type multiFetchSummary struct {
	succeeded     int
	failed        []multiUpdateFailedItem
	canceled      int
	firstAuth     int
	firstAuthLine string
}

func summarizeMultiFetch(entries []multiRemoteEntry, results gitmulti.Results, authLines []string) multiFetchSummary {
	sum := multiFetchSummary{firstAuth: -1}
	for i, r := range results {
		name := r.Target.Name
		var rs *repoState
		if i < len(entries) {
			rs = entries[i].repo
			if name == "" {
				name = entries[i].name
			}
		}
		if r.Err == nil && !r.Skipped {
			sum.succeeded++
			continue
		}
		if errors.Is(r.Err, context.Canceled) {
			sum.canceled++
			continue
		}
		sum.failed = append(sum.failed, multiUpdateFailedItem{repo: rs, name: name, err: r.Err})
		if errors.Is(r.Err, gitx.ErrAuthRequired) && sum.firstAuth < 0 {
			sum.firstAuth = i
			if i < len(authLines) {
				sum.firstAuthLine = authLines[i]
			}
		}
	}
	return sum
}

func formatMultiFetchToast(sum multiFetchSummary) string {
	if sum.succeeded == 0 && len(sum.failed) == 0 {
		return ""
	}
	if len(sum.failed) == 0 {
		return locales.GitMultiFetchDone(sum.succeeded)
	}
	names := make([]string, len(sum.failed))
	for i, f := range sum.failed {
		names[i] = f.name
	}
	failedList := strings.Join(names, ", ")
	if sum.succeeded == 0 {
		return locales.GitMultiFetchFailed(failedList)
	}
	return locales.GitMultiFetchPartial(sum.succeeded, failedList)
}

func (w *Workbench) fetchGit() {
	repos := w.git.orderedOpenRepos()
	if len(repos) < 2 {
		w.runRemote(remoteFetch)
		return
	}
	w.runMultiGitFetch(repos)
}

func (w *Workbench) runMultiGitFetch(repos []*repoState) {
	var targets []*repoState
	for _, rs := range repos {
		if rs != nil && !rs.closed && rs.repo != nil && !rs.writeBlocked() {
			targets = append(targets, rs)
		}
	}
	if len(targets) == 0 {
		return
	}
	parentCtx := w.trust.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	batchCtx, cancel := context.WithCancel(parentCtx)
	op := &remoteOp{kind: remoteFetch, cancel: cancel}

	entries := make([]multiRemoteEntry, len(targets))
	gitTargets := make([]gitmulti.Target, len(targets))
	resumes := make([]func(), len(targets))
	for i, rs := range targets {
		rs.busy = true
		rs.remote = op
		resumes[i] = rs.autoFetch.pauseWrite()
		entries[i] = multiRemoteEntry{
			repo:    rs,
			repoGen: rs.gen,
			gitRepo: rs.repo,
			repoCtx: rs.ctx,
			name:    rs.displayName(),
			root:    rs.repo.Root(),
		}
		gitTargets[i] = gitmulti.Target{Repo: rs.repo, Name: entries[i].name}
	}
	w.showView(viewGit)
	w.logf(outputGit, false, locales.OutputGitCommand("fetch"))

	shell := w.goos
	var lastProgress time.Time
	var lastRepo string
	progress := func(t gitmulti.Target, line string) {
		now := time.Now()
		if t.Name == lastRepo && now.Sub(lastProgress) < progressInterval {
			return
		}
		lastProgress, lastRepo = now, t.Name
		name := t.Name
		w.updateLive(func() {
			if line == "" {
				op.progress = locales.GitRemoteRepoProgress(name, locales.GitFetching())
			} else {
				op.progress = locales.GitRemoteRepoProgress(name, line)
			}
		})
	}

	go func() {
		defer cancel()
		defer func() {
			for _, resume := range resumes {
				if resume != nil {
					resume()
				}
			}
		}()
		results := gitmulti.Fetch(batchCtx, gitTargets, gitx.RemoteOptions{}, multiRemoteConcurrency, progress)
		authLines := make([]string, len(entries))
		for i, r := range results {
			if errors.Is(r.Err, gitx.ErrAuthRequired) && entries[i].gitRepo != nil {
				authLines[i] = shellLine(entries[i].gitRepo.CommandLine("fetch", gitx.RemoteOptions{}), shell)
			}
		}
		statuses := make([]statusResult, len(entries))
		for i, e := range entries {
			if e.gitRepo != nil && e.repoCtx != nil && e.repoCtx.Err() == nil {
				statuses[i] = e.repo.read(e.repoCtx, e.gitRepo)
			}
		}
		w.update(func() {
			for i, e := range entries {
				if w.git.repoValid(e.repo, e.repoGen) {
					e.repo.busy = false
					if e.repo.remote == op {
						e.repo.remote = nil
					}
					e.repo.historyDirty.Store(true)
					if statuses[i].seq != 0 {
						w.applyStatus(e.repo, statuses[i])
					} else if e.repo.sched != nil {
						e.repo.sched.GitDirChanged()
					}
				}
			}
			w.finishMultiGitFetch(entries, results, authLines)
		})
	}()
}

func (w *Workbench) finishMultiGitFetch(entries []multiRemoteEntry, results gitmulti.Results, authLines []string) {
	sum := summarizeMultiFetch(entries, results, authLines)
	for _, f := range sum.failed {
		if f.err != nil {
			w.logf(outputGit, true, locales.OutputGitRepoCommandFailed(f.name, "fetch", gitMessage(f.err)))
		}
	}
	msg := formatMultiFetchToast(sum)
	if msg == "" {
		return
	}
	if sum.firstAuth >= 0 && sum.firstAuth < len(entries) && strings.TrimSpace(sum.firstAuthLine) != "" {
		auth := entries[sum.firstAuth]
		line := sum.firstAuthLine
		w.toastAction(msg, locales.GitRunInTerminal(), func() {
			if w.git.repoValid(auth.repo, auth.repoGen) {
				w.runInTerminal(auth.root, line)
			}
		})
		return
	}
	w.toast(msg)
}
