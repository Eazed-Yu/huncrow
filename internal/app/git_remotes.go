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
	if w.git.repo == nil {
		return
	}
	d := &formDialog{id: "git-remotes-dialog", title: locales.GitManageRemotesTitle(), cancelLabel: locales.ActionCloseTab()}
	var remotes []gitx.Remote
	loading := true
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		if loading {
			ui.Text(c, locales.GitLoading()).FontSize(theme.FontUI).TextColor(p.Text2)
		} else if len(remotes) == 0 && d.err == "" {
			ui.Text(c, locales.GitNoRemotes()).FontSize(theme.FontUI).TextColor(p.Text2)
		}
		ui.Scroll(c.Key("remotes-list")).MaxHeight(theme.MenuMaxHeight).Gap(theme.Space4).AlignItems(ui.Stretch).
			Children(func() {
				for _, remote := range remotes {
					w.gitRemoteRow(c.Key(remote.Name), p, d, remote)
				}
			})
		ui.Row(c).Gap(theme.Space6).Children(func() {
			IconButton{Icon: icons.Add, Label: locales.GitRemoteAdd(), Disabled: w.git.writeBlocked()}.
				Build(c.Key("remote-add")).OnClick(func() { w.editGitRemote(gitx.Remote{}) })
			ui.Text(c, locales.GitRemoteAdd()).FontSize(theme.FontUI).TextColor(p.Text2)
		})
	}
	w.showGitForm(d)
	gitFormRead(w, d, (*gitx.Repo).Remotes, func(items []gitx.Remote, err error) {
		remotes, loading = items, false
		if err != nil {
			d.err = gitMessage(err)
		}
	})
}

func (w *Workbench) gitRemoteRow(c *ui.Context, p *theme.Palette, d *formDialog, r gitx.Remote) {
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
		IconButton{Icon: icons.Edit, Label: locales.GitRemoteEdit(), Disabled: d.running || w.git.writeBlocked()}.
			Build(c.Key("remote-edit")).OnClick(func() { w.editGitRemote(r) })
		IconButton{Icon: icons.Delete, Label: locales.ActionDelete(), Danger: true, Disabled: d.running || w.git.writeBlocked()}.
			Build(c.Key("remote-remove")).OnClick(func() { w.askRemoveGitRemote(d, r.Name) })
	})
}

func (w *Workbench) editGitRemote(old gitx.Remote) {
	name, url := old.Name, old.FetchURL
	title := locales.GitRemoteAddTitle()
	if old.Name != "" {
		title = locales.GitRemoteEditTitle()
	}
	d := &formDialog{id: "git-remote-edit-dialog", title: title, primary: locales.ActionSave(), cancel: w.openRemotesForm}
	d.body = func(c *ui.Context, p *theme.Palette, d *formDialog) {
		d.field(c, p, "remote-name", locales.GitRemoteName(), &name, true)
		d.field(c, p, "remote-url", locales.GitRemoteURL(), &url, false)
	}
	d.rules = []formRule{requiredField(&name), requiredField(&url)}
	d.submit = func() {
		updated := gitx.Remote{Name: strings.TrimSpace(name), FetchURL: strings.TrimSpace(url)}
		w.applyRemoteForm(d, &old, updated)
	}
	w.showGitForm(d)
}

func (w *Workbench) applyRemoteForm(d *formDialog, old *gitx.Remote, next gitx.Remote) {
	rs := d.repo
	if rs == nil {
		rs = w.git.repoState
	}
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
			if w.git.isActiveRepoState(rs) {
				d.err = gitMessage(err)
				w.gitFailed(err, "remote configure")
			}
			return
		}
		w.invalidateEditorGitHostingFor(rs)
		if w.git.isActiveRepoState(rs) {
			w.toast(locales.GitRemoteSaved(next.Name))
			w.openRemotesForm()
		}
	})
}

func (w *Workbench) askRemoveGitRemote(d *formDialog, name string) {
	w.ask = &askRequest{title: locales.GitRemoteRemove(name), confirm: locales.ActionDelete(), danger: true, open: true, do: func() {
		if w.form != d {
			return
		}
		w.submitGitForm(d, "remote remove", false, func(ctx context.Context, repo *gitx.Repo) error {
			return repo.RemoveRemote(ctx, name)
		}, func() {
			w.invalidateEditorGitHosting()
			w.toast(locales.GitRemoteRemoved(name))
			w.openRemotesForm()
		})
	}}
}
