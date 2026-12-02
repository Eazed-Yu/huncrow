package app

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type gitPushForm struct {
	form                      *formDialog
	repo                      *repoState
	repoGen                   uint64
	source, name              string
	isCommit, hasUpstream     bool
	remote, target, tags      string
	force, upstream           bool
	remotes                   []string
	preview                   gitx.PushPreview
	previewFor                gitx.RemoteOptions
	loading, previewOK, focus bool
	input                     ui.Handle
	commits, files            ui.ListState
	hash                      string
	detail                    gitx.CommitDetail
	detailLoading             bool
	detailErr                 string
}

func (s *gitPushForm) options() gitx.RemoteOptions {
	tags := gitx.TagsNone
	switch s.tags {
	case "follow":
		tags = gitx.TagsFollow
	case "all":
		tags = gitx.TagsAll
	}
	return gitx.RemoteOptions{Remote: s.remote, Source: s.source, Branch: strings.TrimSpace(s.target),
		Force: s.force, TagsMode: tags, SetUpstream: s.upstream && !s.isCommit}
}

func (s *gitPushForm) canPush() bool {
	opts := s.options()
	return s.previewOK && !s.loading && opts.Branch != "" && opts.Remote != "" &&
		opts.Branch == s.previewFor.Branch && opts.Remote == s.previewFor.Remote &&
		(len(s.preview.Commits) > 0 || opts.TagsMode != gitx.TagsNone)
}

func pushDestination(source, upstream string, commit bool, remotes []gitx.Remote) (remote, target string) {
	remote, target = splitRemoteBranch(upstream, remotes)
	if !slices.ContainsFunc(remotes, func(r gitx.Remote) bool { return r.Name == remote }) {
		remote, target = "", ""
	}
	if remote == "" && len(remotes) > 0 {
		remote = remotes[0].Name
		if slices.ContainsFunc(remotes, func(r gitx.Remote) bool { return r.Name == "origin" }) {
			remote = "origin"
		}
	}
	if target == "" && !commit {
		target = strings.TrimPrefix(source, "refs/heads/")
	}
	return remote, target
}

func (s *gitPushForm) targetRepo(w *Workbench) *repoState {
	if s.repo != nil {
		return s.repo
	}
	return w.git.repoState
}

func (w *Workbench) openPushForm(name string, isCommit bool) {
	if name == "" && !isCommit && len(w.git.multiPushEligibleRepos()) >= 2 {
		w.openMultiPushForm(nil)
		return
	}
	w.openPushFormFor(w.git.repoState, name, isCommit)
}

func (w *Workbench) openPushFormFor(rs *repoState, name string, isCommit bool) {
	if rs == nil {
		rs = w.git.repoState
	}
	if rs == nil || rs.repo == nil || !rs.loaded || rs.writeBlocked() || rs.integrationBlocked() {
		return
	}
	if name == "" {
		name, isCommit = rs.status.Branch, rs.status.Detached
		if isCommit {
			name = rs.status.Head
		}
		if name == "" {
			w.toast(locales.GitPushNoCommits())
			return
		}
	}
	s := &gitPushForm{repo: rs, repoGen: rs.gen, name: name, source: "refs/heads/" + name, isCommit: isCommit, tags: "none"}
	if isCommit {
		s.source, s.name = name, name[:min(7, len(name))]
	}
	d := &formDialog{id: "push-dialog", title: locales.GitPushTitle(), primary: locales.GitPush(), wide: true, disabled: true,
		modSubmit: true, submitKey: "push-confirm"}
	s.form = d
	d.rules = []formRule{{&s.target, func() string {
		if !s.canPush() && len(s.remotes) != 0 && s.options().Branch == "" {
			return locales.GitFieldRequired()
		}
		return ""
	}}}
	d.body = func(c *ui.Context, p *theme.Palette, _ *formDialog) {
		w.pushFormBody(c, p, s)
		d.disabled = !s.canPush() || rs.writeBlocked() || rs.integrationBlocked()
	}
	d.submit = func() { w.confirmGitPush(s) }
	w.showGitFormFor(rs, d)
	w.prepareGitPush(s)
}

type pushRefs struct {
	branches []gitx.Branch
	remotes  []gitx.Remote
}

func (w *Workbench) prepareGitPush(s *gitPushForm) {
	current := s.targetRepo(w).status.Branch
	gitFormRead(w, s.form, func(repo *gitx.Repo, ctx context.Context) (pushRefs, error) {
		remotes, err := repo.Remotes(ctx)
		if err != nil {
			return pushRefs{}, err
		}
		branches, err := repo.Branches(ctx)
		return pushRefs{branches: branches, remotes: remotes}, err
	}, func(refs pushRefs, err error) {
		if err != nil {
			s.form.err = gitMessage(err)
			return
		}
		if len(refs.remotes) == 0 {
			s.form.err = locales.GitNoRemotes()
			return
		}
		branch := strings.TrimPrefix(s.source, "refs/heads/")
		if s.isCommit {
			branch = current
		}
		upstream := ""
		for _, b := range refs.branches {
			if !b.Remote && b.Name == branch {
				upstream = b.Upstream
				break
			}
		}
		s.hasUpstream, s.upstream = upstream != "", upstream == "" && !s.isCommit
		for _, r := range refs.remotes {
			s.remotes = append(s.remotes, r.Name)
		}
		remote, target := pushDestination(s.source, upstream, s.isCommit, refs.remotes)
		s.remote = remote
		if !s.form.edited[&s.target] {
			s.target = target
		}
		w.refreshPushPreview(s)
	})
}

func (w *Workbench) refreshPushPreview(s *gitPushForm) {
	opts := s.options()
	s.previewFor, s.previewOK, s.preview, s.hash = opts, false, gitx.PushPreview{}, ""
	s.form.err, s.detailErr = "", ""
	s.detail, s.detailLoading = gitx.CommitDetail{}, false
	s.loading = opts.Remote != "" && opts.Branch != ""
	if !s.loading {
		s.form.generation++
		return
	}
	gitFormRead(w, s.form, func(repo *gitx.Repo, ctx context.Context) (gitx.PushPreview, error) {
		return repo.PushPreview(ctx, opts, gitHistoryPageSize)
	}, func(preview gitx.PushPreview, err error) {
		s.preview, s.previewOK, s.loading = preview, err == nil, false
		if err != nil {
			s.form.err = gitMessage(err)
			return
		}
		if len(preview.Commits) > 0 {
			w.selectPushCommit(s, preview.Commits[0].Hash)
		}
	})
}

func (w *Workbench) selectPushCommit(s *gitPushForm, hash string) {
	s.hash, s.detail, s.detailErr, s.detailLoading = hash, gitx.CommitDetail{}, "", true
	gitFormRead(w, s.form, func(repo *gitx.Repo, ctx context.Context) (gitx.CommitDetail, error) {
		return repo.CommitDetails(ctx, hash)
	}, func(detail gitx.CommitDetail, err error) {
		s.detail, s.detailLoading = detail, false
		if err != nil {
			s.detailErr = gitMessage(err)
		}
	})
}

func (w *Workbench) pushFormBody(c *ui.Context, p *theme.Palette, s *gitPushForm) {
	d := s.form
	rs := s.targetRepo(w)
	if reason := rs.integrationBlocked(); reason {
		ui.Text(c, locales.GitOperationInProgress()).FontSize(theme.FontUI).TextColor(p.Deleted)
	}
	w.pushTargetRow(c, p, s)
	if s.preview.Diverged {
		ui.Column(c.Key("push-warning")).Padding(theme.Space8).Gap(theme.Space6).Background(p.ErrSoft).
			Radius(theme.RadiusM).Children(func() {
			ui.Text(c, locales.GitPushDiverged()).FontSize(theme.FontUI).TextColor(p.Text)
			canUpdate := !rs.integrationBlocked() && canUpdateForPush(rs.status, s.options())
			setButtonDisabled(textButton(c.Key("push-update-first"), p, locales.GitPushUpdateFirst(), buttonNormal),
				!canUpdate).OnClick(func() { w.pushUpdateFirst(s) })
			if !canUpdate {
				ui.Text(c, locales.GitPushRetryUnavailable()).FontSize(theme.FontSmall).TextColor(p.Text2)
			}
		})
	}
	w.pushPreviewView(c, p, s)
	ui.Row(c.Key("push-options")).Gap(theme.Space10).AlignItems(ui.Center).Children(func() {
		selectControl(c.Key("push-tags"), p, locales.GitPushTagsLabel(), &s.tags, []string{"none", "follow", "all"},
			func(choice string) string {
				switch choice {
				case "follow":
					return locales.GitPushTagsFollow()
				case "all":
					return locales.GitPushTagsAll()
				default:
					return locales.GitPushTagsNone()
				}
			}, d.running)
		d.check(c.Key("push-force"), p, locales.GitPushForce(), &s.force, false)
	})
	d.check(c.Key("push-upstream"), p, locales.GitPushSetUpstream(), &s.upstream, !s.hasUpstream || s.isCommit)
	d.danger = s.force
}

func (w *Workbench) pushTargetRow(c *ui.Context, p *theme.Palette, s *gitPushForm) {
	d := s.form
	ui.Row(c.Key("push-destination")).Gap(theme.Space8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.GitPushTo(s.name)).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(p.Text).SingleLine()
		selectControl(c.Key("push-remote"), p, locales.GitRemoteLabel(), &s.remote, s.remotes, func(v string) string { return v },
			d.running || len(s.remotes) == 0).OnChange(func() { w.refreshPushPreview(s) })
		focused := s.input.Focused(c)
		if len(s.remotes) != 0 && s.focus && !focused && s.previewFor.Branch != s.options().Branch {
			w.refreshPushPreview(s)
		}
		s.focus = focused
		ui.Column(c.Key("push-target-field")).Grow(1).MinWidth(0).Gap(theme.Space4).AlignItems(ui.Stretch).Children(func() {
			label := locales.GitPushTarget()
			ui.Text(c, label).FontSize(theme.FontSmall).TextColor(p.Text2)
			d.input(c.Key("push-target"), p, label, &s.target, true).Bind(&s.input).OnSubmit(func() {
				d.attempted = true
				if len(s.remotes) != 0 {
					w.refreshPushPreview(s)
				}
			})
		})
		if s.preview.NewBranch && s.target == s.previewFor.Branch {
			ui.Text(c, locales.GitPushNewBranch()).FontSize(theme.FontSmall).TextColor(p.AccentText).
				Padding(theme.Space3, theme.Space5).Radius(theme.RadiusS).Background(p.Select).SingleLine()
		}
	})
}

func (w *Workbench) pushPreviewView(c *ui.Context, p *theme.Palette, s *gitPushForm) {
	if s.loading || len(s.remotes) == 0 && s.form.err == "" {
		ui.Text(c, locales.GitLoading()).FontSize(theme.FontUI).TextColor(p.Text2)
		return
	}
	if len(s.preview.Commits) == 0 && s.previewOK {
		ui.Text(c, locales.GitPushNoCommits()).FontSize(theme.FontUI).TextColor(p.Text2)
		return
	}
	ui.Row(c.Key("push-preview")).Height(theme.GitPushListHeight).Gap(theme.Space12).AlignItems(ui.Stretch).
		Children(func() {
			ui.List(c.Key("push-commits"), &s.commits, len(s.preview.Commits)).Grow(1).MinWidth(0).
				ItemKey(func(i int) any { return s.preview.Commits[i].Hash }).Rows(func(row ui.ListRow) {
				cm := s.preview.Commits[row.Index]
				branchMenuButton(row.Context, p, menuEntry{Label: cm.Short + "  " + cm.Subject, Icon: icons.Commit, Checked: cm.Hash == s.hash}).
					OnClick(func() { w.selectPushCommit(s, cm.Hash) })
			})
			w.pushPreviewFiles(c, p, s)
		})
	if s.preview.HasMore {
		ui.Text(c, locales.GitPushHasMore()).FontSize(theme.FontSmall).TextColor(p.Text3)
	}
}

func (w *Workbench) pushPreviewFiles(c *ui.Context, p *theme.Palette, s *gitPushForm) {
	if s.detailLoading && s.hash != "" || s.detailErr != "" {
		msg := s.detailErr
		if msg == "" {
			msg = locales.GitLoading()
		}
		ui.Text(c, msg).Grow(1).FontSize(theme.FontSmall).TextColor(p.Text2)
		return
	}
	ui.List(c.Key("push-files"), &s.files, len(s.detail.Files)).Grow(1).MinWidth(0).
		Label(locales.GitPushOpenChangedFile()).ItemKey(func(i int) any { return s.detail.Files[i].Path }).
		Rows(func(row ui.ListRow) {
			file := s.detail.Files[row.Index]
			branchMenuButton(row.Context, p, menuEntry{Label: file.Path, Icon: icons.Diff}).
				OnClick(func() {
					rs := s.targetRepo(w)
					gen := rs.gen
					w.form = nil
					w.openCommitDiffFor(rs, s.detail, file)
					w.toastAction(locales.GitPushFileOpened(), locales.GitPushBack(), func() {
						if w.git.repoValid(rs, gen) && w.form == nil {
							w.showGitFormFor(rs, s.form)
							w.refreshPushPreview(s)
						}
					})
				})
		})
}
