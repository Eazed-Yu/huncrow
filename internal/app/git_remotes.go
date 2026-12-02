package app

import (
	"context"
	"errors"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func (w *Workbench) openRemotesForm() {
	w.openRemotesFormFor(w.defaultGitRepo())
}

func (w *Workbench) openRemotesFormFor(rs *repoState) {
	if rs == nil {
		rs = w.defaultGitRepo()
	}
	if rs == nil || rs.repo == nil {
		return
	}
	d := &formDialog{
		id:             "git-remotes-dialog",
		title:          locales.GitManageRemotesTitle(),
		cancelLabel:    locales.ActionCloseTab(),
		repoSelectable: true,
	}
	var remotes []gitx.Remote
	loading := true
	loadRemotes := func() {
		gitFormRead(w, d, (*gitx.Repo).Remotes, func(items []gitx.Remote, err error) {
			remotes, loading = items, false
			if err != nil {
				d.err = gitMessage(err)
			}
		})
	}
	d.onRepoSwitch = func(_ *repoState) {
		remotes, loading, d.err = nil, true, ""
		loadRemotes()
	}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		w.gitFormRepoField(c, p, d)
		cur := d.repo
		if cur == nil {
			cur = w.git.repoState
		}
		if loading {
			ui.Text(c, locales.GitLoading()).FontSize(theme.FontUI).TextColor(p.Text2)
		} else if len(remotes) == 0 && d.err == "" {
			ui.Text(c, locales.GitNoRemotes()).FontSize(theme.FontUI).TextColor(p.Text2)
		}
		ui.Scroll(c.Key("remotes-list")).MaxHeight(theme.MenuMaxHeight).Gap(theme.Space4).AlignItems(ui.Stretch).
			Children(func() {
				for _, remote := range remotes {
					w.gitRemoteRow(c.Key(remote.Name), p, d, cur, remote)
				}
			})
		ui.Row(c).Gap(theme.Space6).Children(func() {
			IconButton{Icon: icons.Add, Label: locales.GitRemoteAdd(), Disabled: cur == nil || cur.writeBlocked()}.
				Build(c.Key("remote-add")).OnClick(func() { w.editGitRemoteFor(cur, gitx.Remote{}) })
			ui.Text(c, locales.GitRemoteAdd()).FontSize(theme.FontUI).TextColor(p.Text2)
		})
	}
	w.showGitFormFor(rs, d)
	loadRemotes()
}

func (w *Workbench) gitRemoteRow(c *ui.Context, p *theme.Palette, d *formDialog, rs *repoState, r gitx.Remote) {
	busy := d.running || rs == nil || rs.writeBlocked()
	ui.Row(c).Padding(theme.Space6).Gap(theme.Space6).AlignItems(ui.Center).
		Background(p.Base).Radius(theme.RadiusM).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			ui.Text(c, r.Name).FontSize(theme.FontUI).FontWeight(theme.WeightSemibold).TextColor(p.Text).SingleLine()
			ui.Text(c, r.FetchURL).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine().Tooltip(r.FetchURL)
			if r.PushURL != r.FetchURL {
				url := locales.GitRemotePushURL(r.PushURL)
				ui.Text(c, url).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine().Tooltip(url)
			}
		})
		IconButton{Icon: icons.Edit, Label: locales.GitRemoteEdit(), Disabled: busy}.
			Build(c.Key("remote-edit")).OnClick(func() { w.editGitRemoteFor(rs, r) })
		IconButton{Icon: icons.Delete, Label: locales.ActionDelete(), Danger: true, Disabled: busy}.
			Build(c.Key("remote-remove")).OnClick(func() { w.askRemoveGitRemote(d, r.Name) })
	})
}

func (w *Workbench) editGitRemote(old gitx.Remote) {
	w.editGitRemoteFor(w.git.repoState, old)
}

func (w *Workbench) editGitRemoteFor(rs *repoState, old gitx.Remote) {
	if rs == nil {
		rs = w.git.repoState
	}
	name, url := old.Name, old.FetchURL
	title := locales.GitRemoteAddTitle()
	if old.Name != "" {
		title = locales.GitRemoteEditTitle()
	}
	d := &formDialog{id: "git-remote-edit-dialog", title: title, primary: locales.ActionSave(), cancel: func() { w.openRemotesFormFor(rs) }}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		d.field(c, p, "remote-name", locales.GitRemoteName(), &name, true)
		d.field(c, p, "remote-url", locales.GitRemoteURL(), &url, false)
	}
	d.rules = []formRule{requiredField(&name), requiredField(&url)}
	d.submit = func() {
		updated := gitx.Remote{Name: strings.TrimSpace(name), FetchURL: strings.TrimSpace(url)}
		w.applyRemoteForm(d, &old, updated)
	}
	w.showGitFormFor(rs, d)
}

func (w *Workbench) applyRemoteForm(d *formDialog, old *gitx.Remote, next gitx.Remote) {
	rs := d.repo
	if rs == nil {
		rs = w.git.repoState
	}
	gen := rs.gen
	before := *old
	renamed := false
	d.running = w.startGitMutationFor(rs, "remote configure", false, func(ctx context.Context, repo *gitx.Repo) error {
		if before.Name == "" {
			return repo.AddRemote(ctx, next.Name, next.FetchURL)
		}
		if before.Name != next.Name {
			if err := repo.RenameRemote(ctx, before.Name, next.Name); err != nil {
				return err
			}
			renamed = true
		}
		if before.FetchURL != next.FetchURL {
			return repo.SetRemoteURL(ctx, next.Name, next.FetchURL)
		}
		return nil
	}, func(err error) {
		d.running = false
		if err != nil {
			if renamed {
				old.Name = next.Name
				err = errors.Join(errors.New(locales.GitRemoteRenamedURLFailed(next.Name)), err)
			}
			if w.git.repoValid(rs, gen) {
				d.err = gitMessage(err)
				w.gitFailed(err, "remote configure")
			}
			return
		}
		w.invalidateEditorGitHostingFor(rs)
		if w.git.repoValid(rs, gen) {
			w.toast(locales.GitRemoteSaved(next.Name))
			w.openRemotesFormFor(rs)
		}
	})
}

func (w *Workbench) askRemoveGitRemote(d *formDialog, name string) {
	rs := d.repo
	if rs == nil {
		rs = w.git.repoState
	}
	w.ask = &askRequest{title: locales.GitRemoteRemove(name), confirm: locales.ActionDelete(), danger: true, open: true, do: func() {
		if w.form != d {
			return
		}
		w.submitGitForm(d, "remote remove", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.RemoveRemote(ctx, name)
		}, func() {
			w.invalidateEditorGitHostingFor(rs)
			w.toast(locales.GitRemoteRemoved(name))
			w.openRemotesFormFor(rs)
		})
	}}
}
