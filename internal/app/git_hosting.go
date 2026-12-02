package app

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type hostingLink struct {
	remote, url string
	kind        gitx.HostKind
}

func configuredHostingKind(remote string, hints map[string]string) gitx.HostKind {
	if !strings.Contains(remote, "://") {
		end := 0
		if close := strings.IndexByte(remote, ']'); close >= 0 {
			end = close + 1
		}
		if i := strings.IndexByte(remote[end:], ':'); i >= 0 {
			remote = "ssh://" + remote[:end+i]
		}
	}
	u, err := url.Parse(remote)
	if err != nil || u.Hostname() == "" {
		return gitx.HostUnknown
	}
	name := hints[u.Host]
	if name == "" {
		name = hints[u.Hostname()]
	}
	if name == "" {
		for host, kind := range hints {
			if strings.EqualFold(host, u.Hostname()) || strings.EqualFold(host, u.Host) {
				name = kind
				break
			}
		}
	}
	switch name {
	case "github":
		return gitx.HostGitHub
	case "gitlab":
		return gitx.HostGitLab
	case "bitbucket":
		return gitx.HostBitbucket
	case "gitee":
		return gitx.HostGitee
	case "azure":
		return gitx.HostAzure
	case "gitea":
		return gitx.HostGitea
	default:
		return gitx.HostUnknown
	}
}

func hostingLinks(remotes []gitx.Remote, upstream string, hints map[string]string, build func(string, gitx.Hosting) string) []hostingLink {
	upstreamRemote, _ := splitRemoteBranch(upstream, remotes)
	var choices []hostingLink
	origin := -1
	for _, remote := range remotes {
		hint := configuredHostingKind(strings.TrimSpace(remote.FetchURL), hints)
		if host, ok := gitx.ParseHosting(remote.FetchURL, hint); ok {
			if link := build(remote.Name, host); link != "" {
				item := hostingLink{remote.Name, link, host.Kind}
				if remote.Name == upstreamRemote {
					return []hostingLink{item}
				}
				if remote.Name == "origin" {
					origin = len(choices)
				}
				choices = append(choices, item)
			}
		}
	}
	if origin >= 0 {
		return choices[origin : origin+1]
	}
	return choices
}

func hostingProvider(kind gitx.HostKind) string {
	switch kind {
	case gitx.HostGitHub:
		return locales.GitHostingGitHub()
	case gitx.HostGitLab:
		return locales.GitHostingGitLab()
	case gitx.HostBitbucket:
		return locales.GitHostingBitbucket()
	case gitx.HostGitee:
		return locales.GitHostingGitee()
	case gitx.HostAzure:
		return locales.GitHostingAzure()
	case gitx.HostGitea:
		return locales.GitHostingGitea()
	default:
		return ""
	}
}

func hostingOpenLabel(links []hostingLink, generic string) string {
	if len(links) > 0 && !slices.ContainsFunc(links, func(link hostingLink) bool { return link.kind != links[0].kind }) {
		return locales.GitOpenOnProvider(hostingProvider(links[0].kind))
	}
	return generic
}

func hostingPullLabel(links []hostingLink) string {
	if len(links) > 0 && !slices.ContainsFunc(links, func(link hostingLink) bool { return link.kind != links[0].kind }) {
		if links[0].kind == gitx.HostGitLab {
			return locales.GitCreateMergeOnProvider(hostingProvider(links[0].kind))
		}
		return locales.GitCreatePullOnProvider(hostingProvider(links[0].kind))
	}
	return locales.GitCreatePullRequest()
}

func (w *Workbench) chooseHostingLink(links []hostingLink, copyLink bool) {
	w.chooseHostingLinkFor(w.git.repoState, links, copyLink)
}

func (w *Workbench) chooseHostingLinkFor(rs *repoState, links []hostingLink, copyLink bool) {
	if rs == nil {
		rs = w.git.repoState
	}
	use := w.services.OpenURL
	title, primary := locales.GitHostingChooseRemote(), locales.ActionOpen()
	if copyLink {
		use = w.services.WriteClipboard
		primary = locales.GitCopyHostingLink()
	}
	switch len(links) {
	case 0:
		w.toast(locales.GitHostingUnavailable())
	case 1:
		use(links[0].url)
	default:
		w.hostingRemoteDialogFor(rs, links, title, primary, use)
	}
}

func (w *Workbench) hostingRemoteDialog(links []hostingLink, title, primary string, use func(string)) {
	w.hostingRemoteDialogFor(w.git.repoState, links, title, primary, use)
}

func (w *Workbench) hostingRemoteDialogFor(rs *repoState, links []hostingLink, title, primary string, use func(string)) {
	if rs == nil {
		rs = w.git.repoState
	}
	d := &formDialog{id: "git-hosting-remotes", title: title, primary: primary, repoBound: true, repo: rs}
	var list ui.ListState
	keyboardRows(&list)
	list.Choose(0)
	d.available = func() bool { return *list.Selected >= 0 && *list.Selected < len(links) }
	d.submit = func() {
		w.dismissForm(d)
		use(links[*list.Selected].url)
	}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		height := min(theme.GitRevisionListHeight, float32(len(links))*theme.GitRowHeight)
		listTheme(c, p).Grow(0).Shrink(0).Basis(height).Children(func() {
			ui.List(c.Key("git-hosting-remote-list"), &list, len(links)).Grow(1).MinHeight(0).AutoFocus().
				ItemKey(func(i int) any { return links[i].remote }).OnSubmit(d.trySubmit).
				Rows(func(row ui.ListRow) {
					link := links[row.Index]
					color := p.Text
					if row.Selected() {
						color = p.AccentText
					}
					ui.Text(row.Context, locales.GitHostingRemoteChoice(link.remote, hostingProvider(link.kind))).
						Height(theme.GitRowHeight).SingleLine().Padding(0, theme.Space6).FontSize(theme.FontUI).TextColor(color).Cursor(ui.CursorPointer)
				})
		})
	}
	w.showForm(d)
}

func (w *Workbench) hostingCommitLinks(hash string) []hostingLink {
	return w.hostingCommitLinksFor(w.gitLogRepo(), hash)
}

func (w *Workbench) hostingCommitLinksFor(rs *repoState, hash string) []hostingLink {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil {
		return nil
	}
	return hostingLinks(rs.fileHosting.remotes, rs.status.Upstream, w.set.GitHostingKind,
		func(_ string, h gitx.Hosting) string { return h.CommitURL(hash) })
}

func (w *Workbench) hostingCommitEntries(hash string) []menuEntry {
	return w.hostingCommitEntriesFor(w.gitLogRepo(), hash)
}

func (w *Workbench) hostingCommitEntriesFor(rs *repoState, hash string) []menuEntry {
	links := w.hostingCommitLinksFor(rs, hash)
	if len(links) == 0 {
		return nil
	}
	return []menuEntry{{Action: "git.openCommitOnHosting", Icon: icons.ExternalLink, Label: hostingOpenLabel(links, locales.GitOpenCommitOnHosting()),
		Shortcut: w.shortcut("git.openCommitOnHosting").Text, Do: func() { w.chooseHostingLinkFor(rs, links, false) }}}
}

func (w *Workbench) openGitCommitOnHosting() {
	entries := w.gitActionEntries()
	if len(entries) == 1 {
		rs := entries[0].repo
		if rs == nil {
			rs = w.gitLogRepo()
		}
		w.chooseHostingLinkFor(rs, w.hostingCommitLinksFor(rs, entries[0].commit.Hash), false)
	}
}

func hostingDefaultBranch(branches []gitx.Branch, remote, remoteHead string) string {
	prefix := remote + "/"
	var matching string
	ambiguous := false
	for _, branch := range branches {
		if name, ok := strings.CutPrefix(branch.Name, prefix); ok && branch.Remote && branch.Commit == remoteHead && remoteHead != "" {
			ambiguous = ambiguous || matching != ""
			matching = name
		}
	}
	if matching != "" && !ambiguous {
		return matching
	}
	for _, want := range []string{"main", "master"} {
		if slices.ContainsFunc(branches, func(branch gitx.Branch) bool { return branch.Remote && branch.Name == prefix+want }) {
			return want
		}
	}
	for _, want := range []string{"main", "master"} {
		if slices.ContainsFunc(branches, func(branch gitx.Branch) bool { return !branch.Remote && branch.Name == want }) {
			return want
		}
	}
	return ""
}

func readHostingDefaults(ctx context.Context, repo *gitx.Repo, remotes []gitx.Remote, branches []gitx.Branch) (map[string]string, []error) {
	defaults := make(map[string]string, len(remotes))
	var errs []error
	for _, remote := range remotes {
		// Branches omits symbolic remote HEAD. A matching unique ref identifies it.
		head, err := repo.ResolveRev(ctx, "refs/remotes/"+remote.Name+"/HEAD")
		if err != nil && !errors.Is(err, gitx.ErrUnknownRev) && !errors.Is(err, context.Canceled) {
			errs = append(errs, err)
			continue
		}
		defaults[remote.Name] = hostingDefaultBranch(branches, remote.Name, head)
	}
	return defaults, errs
}

func (w *Workbench) hostingCompareLinks(branch string, remotes []gitx.Remote, defaults map[string]string) []hostingLink {
	return w.hostingCompareLinksFor(w.git.repoState, branch, remotes, defaults)
}

func (w *Workbench) hostingCompareLinksFor(rs *repoState, branch string, remotes []gitx.Remote, defaults map[string]string) []hostingLink {
	if rs == nil {
		rs = w.git.repoState
	}
	upstream := ""
	if rs != nil {
		upstream = rs.status.Upstream
	}
	return hostingLinks(remotes, upstream, w.set.GitHostingKind, func(remote string, host gitx.Hosting) string {
		if base := defaults[remote]; base != "" && base != branch {
			return host.CompareURL(base, branch)
		}
		return ""
	})
}

func (w *Workbench) hostingBranchEntries(entries []menuEntry, branch string) []menuEntry {
	return w.hostingBranchEntriesFor(w.branchRepo(), entries, branch)
}

func (w *Workbench) hostingBranchEntriesFor(rs *repoState, entries []menuEntry, branch string) []menuEntry {
	b := &w.branches
	links := w.hostingCompareLinksFor(rs, branch, b.remotes, b.hostingDefaults)
	if len(links) == 0 {
		return entries
	}
	return append(entries, menuEntry{Action: "git.createPullRequest", Icon: icons.ExternalLink, Label: hostingPullLabel(links),
		Shortcut: w.shortcut("git.createPullRequest").Text, Do: func() { w.chooseHostingLinkFor(rs, links, false) }})
}

func (w *Workbench) createGitPullRequest() {
	rs := w.git.repoState
	if rs.repo == nil || rs.status.Detached || rs.status.Branch == "" {
		return
	}
	gen, repo, ctx, branch := rs.gen, rs.repo, rs.ctx, rs.status.Branch
	go func() {
		remotes, err := repo.Remotes(ctx)
		var defaults map[string]string
		var defaultErrs []error
		if err == nil {
			var branches []gitx.Branch
			branches, err = repo.Branches(ctx)
			if err == nil {
				defaults, defaultErrs = readHostingDefaults(ctx, repo, remotes, branches)
			}
		}
		w.updateCurrentRepo(rs, gen, func() {
			if rs.status.Branch != branch || rs.status.Detached {
				return
			}
			if err != nil {
				w.gitFailed(err, "for-each-ref")
				return
			}
			for _, readErr := range defaultErrs {
				w.logf(outputGit, true, locales.OutputGitCommandFailed("rev-parse", gitMessage(readErr)))
			}
			w.chooseHostingLink(w.hostingCompareLinks(branch, remotes, defaults), false)
		})
	}()
}
