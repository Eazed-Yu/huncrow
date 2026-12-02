package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitmulti"
	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type multiPushEntry struct {
	repo      *repoState
	repoGen   uint64
	gitRepo   *gitx.Repo
	repoCtx   context.Context
	name      string
	root      string
	options   gitx.RemoteOptions
	parentIdx int
	subPath   string
}

type multiPushOutcomeKind int

const (
	multiPushOK multiPushOutcomeKind = iota
	multiPushRejected
	multiPushBlocked
	multiPushAuthRequired
	multiPushCanceled
	multiPushFailed
)

type multiPushOutcomeItem struct {
	repo     *repoState
	repoGen  uint64
	name     string
	root     string
	options  gitx.RemoteOptions
	kind     multiPushOutcomeKind
	blocked  []string
	err      error
	authLine string
}

type multiPushSummary struct {
	items     []multiPushOutcomeItem
	succeeded int
	failed    int
	canceled  int
	// firstAuth is the index of the first item requiring authentication, or -1.
	firstAuth int
}

// buildMultiPushEntries builds the batch entries and remapped gitmulti.PushTarget
// slice for all checked rows in s.
func buildMultiPushEntries(s *gitMultiPushForm) ([]multiPushEntry, []gitmulti.PushTarget) {
	checked := s.checkedIndices()
	if len(checked) == 0 {
		return nil, nil
	}
	posOf := make(map[int]int, len(checked))
	for pos, rowIdx := range checked {
		posOf[rowIdx] = pos
	}
	tags := s.tagsMode()
	entries := make([]multiPushEntry, len(checked))
	targets := make([]gitmulti.PushTarget, len(checked))
	for pos, rowIdx := range checked {
		row := s.rows[rowIdx]
		pIdx := -1
		subPath := ""
		if row.parentIdx >= 0 {
			if mapped, ok := posOf[row.parentIdx]; ok {
				pIdx = mapped
				subPath = row.subPath
			}
		}
		opts := row.pushOptions(tags, s.force, s.upstream)
		var gitRepo *gitx.Repo
		var repoCtx context.Context
		root := ""
		if row.repo != nil {
			gitRepo = row.repo.repo
			repoCtx = row.repo.ctx
			if gitRepo != nil {
				root = gitRepo.Root()
			}
		}
		entries[pos] = multiPushEntry{
			repo:      row.repo,
			repoGen:   row.repoGen,
			gitRepo:   gitRepo,
			repoCtx:   repoCtx,
			name:      row.name,
			root:      root,
			options:   opts,
			parentIdx: pIdx,
			subPath:   subPath,
		}
		targets[pos] = gitmulti.PushTarget{
			Target:  gitmulti.Target{Repo: gitRepo, Name: row.name},
			Options: opts,
			Parent:  pIdx,
			Path:    subPath,
		}
	}
	return entries, targets
}

// multiPushProtectedTargets returns display strings ("repo (branch)") for all
// entries whose target branch matches a protected branch name.
func multiPushProtectedTargets(entries []multiPushEntry) []string {
	var out []string
	for _, e := range entries {
		if protectedPushTarget(e.options.Branch) {
			branch := strings.TrimPrefix(e.options.Branch, "refs/heads/")
			out = append(out, e.name+" ("+branch+")")
		}
	}
	return out
}

func (w *Workbench) confirmMultiGitPush(s *gitMultiPushForm) {
	if s == nil || !s.canPush() {
		return
	}
	entries, targets := buildMultiPushEntries(s)
	if len(entries) == 0 {
		return
	}
	if !confirmForcePush(gitx.RemoteOptions{Force: s.force}, w.set.GitConfirmForcePush) {
		w.form = nil
		if w.git.multiPush == s {
			w.git.multiPush = nil
		}
		w.runMultiGitPush(entries, targets)
		return
	}
	body := locales.GitPushForceBody()
	if protected := multiPushProtectedTargets(entries); len(protected) > 0 {
		body += "\n" + locales.GitMultiPushForceProtected(strings.Join(protected, ", "))
	}
	w.ask = &askRequest{
		title:   locales.GitMultiPushForceTitle(len(entries)),
		body:    body,
		confirm: locales.GitPush(),
		danger:  true,
		open:    true,
		do: func() {
			if w.form == s.form && s.canPush() {
				nextEntries, nextTargets := buildMultiPushEntries(s)
				if len(nextEntries) == 0 {
					return
				}
				w.form = nil
				if w.git.multiPush == s {
					w.git.multiPush = nil
				}
				w.runMultiGitPush(nextEntries, nextTargets)
			}
		},
	}
}

func (w *Workbench) runMultiGitPush(entries []multiPushEntry, targets []gitmulti.PushTarget) {
	if len(entries) == 0 {
		return
	}
	parentCtx := w.trust.ctx
	if parentCtx == nil {
		parentCtx = context.Background()
	}
	batchCtx, cancel := context.WithCancel(parentCtx)
	op := &remoteOp{kind: remotePush, cancel: cancel}

	resumes := make([]func(), len(entries))
	for i, e := range entries {
		if e.repo == nil || !w.git.repoValid(e.repo, e.repoGen) || e.repo.repo == nil || e.repo.writeBlocked() || e.repo.integrationBlocked() {
			for j := range i {
				if entries[j].repo != nil && w.git.repoValid(entries[j].repo, entries[j].repoGen) {
					entries[j].repo.busy = false
					if entries[j].repo.remote == op {
						entries[j].repo.remote = nil
					}
				}
				if resumes[j] != nil {
					resumes[j]()
				}
			}
			cancel()
			return
		}
		e.repo.busy = true
		e.repo.remote = op
		resumes[i] = e.repo.autoFetch.pauseWrite()
	}
	w.showView(viewGit)
	w.logf(outputGit, false, locales.OutputGitCommand("push"))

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
				op.progress = locales.GitRemoteRepoProgress(name, locales.GitPushing())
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
		results := gitmulti.PushAll(batchCtx, targets, progress)
		authLines := make([]string, len(entries))
		for i, r := range results {
			if errors.Is(r.Err, gitx.ErrAuthRequired) && entries[i].gitRepo != nil {
				authLines[i] = shellLine(entries[i].gitRepo.CommandLine("push", entries[i].options), shell)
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
			w.finishMultiGitPush(entries, results, authLines)
		})
	}()
}

// classifyMultiPushResults categorizes each gitmulti.PushResult into success,
// rejected, submodule-blocked, auth-required, canceled, or other error, and
// records the first repository requiring authentication so auth is prompted once.
func classifyMultiPushResults(entries []multiPushEntry, results []gitmulti.PushResult, authLines []string) multiPushSummary {
	summary := multiPushSummary{
		items:     make([]multiPushOutcomeItem, len(results)),
		firstAuth: -1,
	}
	for i, res := range results {
		item := multiPushOutcomeItem{
			name: res.Target.Name,
			err:  res.Err,
		}
		if i < len(entries) {
			item.repo = entries[i].repo
			item.repoGen = entries[i].repoGen
			if item.name == "" {
				item.name = entries[i].name
			}
			item.root = entries[i].root
			item.options = entries[i].options
		}
		if i < len(authLines) {
			item.authLine = authLines[i]
		}
		switch {
		case res.Err == nil && !res.Skipped:
			item.kind = multiPushOK
			summary.succeeded++
		case len(res.Blocked) > 0 || errors.Is(res.Err, gitx.ErrSubmoduleNotPushed):
			item.kind = multiPushBlocked
			item.blocked = res.Blocked
			if len(item.blocked) == 0 {
				var subErr *gitx.SubmoduleNotPushedError
				if errors.As(res.Err, &subErr) {
					item.blocked = subErr.Paths
				}
			}
			summary.failed++
		case errors.Is(res.Err, context.Canceled):
			item.kind = multiPushCanceled
			summary.canceled++
		case errors.Is(res.Err, gitx.ErrAuthRequired):
			item.kind = multiPushAuthRequired
			if summary.firstAuth < 0 {
				summary.firstAuth = i
			}
			summary.failed++
		case errors.Is(res.Err, gitx.ErrPushRejected):
			item.kind = multiPushRejected
			summary.failed++
		default:
			item.kind = multiPushFailed
			summary.failed++
		}
		summary.items[i] = item
	}
	return summary
}

func (w *Workbench) finishMultiGitPush(entries []multiPushEntry, results []gitmulti.PushResult, authLines []string) {
	summary := classifyMultiPushResults(entries, results, authLines)
	for _, item := range summary.items {
		if item.kind == multiPushFailed && item.err != nil {
			w.logf(outputGit, true, locales.OutputGitRepoCommandFailed(item.name, "push", gitMessage(item.err)))
		}
	}
	if summary.firstAuth >= 0 {
		authItem := summary.items[summary.firstAuth]
		w.offerGitTerminalFor(authItem.repo, authItem.root, authItem.authLine)
	}
	if summary.failed == 0 {
		if summary.succeeded > 0 {
			w.toast(locales.GitMultiPushDone(summary.succeeded))
		}
		return
	}
	w.openMultiPushResultDialog(summary)
}

func (w *Workbench) openMultiPushResultDialog(summary multiPushSummary) {
	d := &formDialog{
		id:          "multi-push-result-dialog",
		title:       locales.GitMultiPushResultTitle(),
		cancelLabel: locales.ActionClose(),
		wide:        true,
	}
	d.body = func(c *ui.Context, p *theme.Palette, _ *formDialog) {
		ui.Scroll(c.Key("multi-push-results")).MaxHeight(theme.GitMultiPushListMax).AlignItems(ui.Stretch).
			Gap(theme.Space6).Padding(0, theme.ScrollbarGutter, 0, 0).Children(func() {
			for i, item := range summary.items {
				w.multiPushResultRow(c.Key(i), p, item)
			}
		})
	}
	w.showForm(d)
}

func (w *Workbench) multiPushResultRow(c *ui.Context, p *theme.Palette, item multiPushOutcomeItem) {
	icon, iconColor := icons.Check, p.Added
	statusText := locales.GitPushDone()
	statusColor := p.Text2
	switch item.kind {
	case multiPushOK:
	case multiPushRejected:
		icon, iconColor = icons.Warning, p.Deleted
		statusText = locales.GitMultiPushItemRejected()
		statusColor = p.Deleted
	case multiPushBlocked:
		icon, iconColor = icons.Warning, p.Warning
		if len(item.blocked) > 0 {
			statusText = locales.GitMultiPushItemBlocked(strings.Join(item.blocked, ", "))
		} else {
			statusText = locales.GitMultiPushItemBlockedGeneric()
		}
		statusColor = p.Warning
	case multiPushAuthRequired:
		icon, iconColor = icons.Warning, p.Deleted
		statusText = locales.GitAuthRequired()
		statusColor = p.Deleted
	case multiPushCanceled:
		icon, iconColor = icons.Close, p.Text3
		statusText = locales.GitMultiPushItemCanceled()
		statusColor = p.Text3
	default:
		icon, iconColor = icons.Error, p.Deleted
		if item.err != nil {
			statusText = gitFailureLine(item.err)
		}
		statusColor = p.Deleted
	}

	dest := ""
	if item.options.Remote != "" && item.options.Branch != "" {
		dest = item.options.Remote + "/" + strings.TrimPrefix(item.options.Branch, "refs/heads/")
	}

	ui.Column(c).Padding(theme.Space8, theme.Space10).Gap(theme.Space4).AlignItems(ui.Stretch).
		Radius(theme.RadiusM).Background(p.Base).Border(theme.Hairline, p.Line).Children(func() {
		ui.Row(c).Gap(theme.Space6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icon).FontSize(theme.IconSmall).TextColor(iconColor).Shrink(0)
			ui.Text(c, item.name).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(p.Text).SingleLine()
			if dest != "" {
				ui.Text(c, dest).FontSize(theme.FontSmall).TextColor(p.Text3).SingleLine()
			}
			ui.Spacer(c)
			if item.kind == multiPushOK || item.kind == multiPushCanceled {
				ui.Text(c, statusText).FontSize(theme.FontSmall).TextColor(statusColor).SingleLine().Shrink(0)
			}
		})
		if item.kind != multiPushOK && item.kind != multiPushCanceled {
			ui.Text(c, statusText).FontSize(theme.FontSmall).TextColor(statusColor)
		}
		if item.kind == multiPushRejected {
			canRetry := item.repo != nil && w.git.repoValid(item.repo, item.repoGen) &&
				canUpdateForPush(item.repo.status, item.options) &&
				!item.repo.integrationBlocked() && !item.repo.writeBlocked()
			if canRetry {
				ui.Row(c.Key("retry")).Gap(theme.Space6).Padding(theme.Space2, 0, 0, 0).Children(func() {
					textButton(c.Key("merge-retry"), p, locales.GitPushMergeRetry(), buttonSmallPrimary).
						OnClick(func() { w.retryRejectedPushFor(item.repo, item.options, gitx.UpdateMerge) })
					textButton(c.Key("rebase-retry"), p, locales.GitPushRebaseRetry(), buttonSmall).
						OnClick(func() { w.retryRejectedPushFor(item.repo, item.options, gitx.UpdateRebase) })
				})
			} else {
				ui.Text(c, locales.GitPushRetryUnavailable()).FontSize(theme.FontSmall).TextColor(p.Text3)
			}
		}
	})
}

// gitFailureLine keeps Git's error lines and drops progress output; the full
// message goes to the Git output channel.
func gitFailureLine(err error) string {
	var keep []string
	last := ""
	for line := range strings.SplitSeq(gitMessage(err), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "":
		case strings.HasPrefix(line, "error:"), strings.HasPrefix(line, "fatal:"),
			strings.HasPrefix(line, "!"), strings.HasPrefix(line, "remote: error:"):
			keep = append(keep, line)
		default:
			last = line
		}
	}
	if len(keep) == 0 {
		return last
	}
	return strings.Join(keep, " ")
}
