package app

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

type workspaceTrust struct {
	id       gitx.WorkspaceIdentity
	ctx      context.Context
	cancel   context.CancelFunc
	changing bool
}

func (w *Workbench) allowWorkspace(id gitx.WorkspaceIdentity) {
	w.trust.id = id
	w.trust.ctx, w.trust.cancel = context.WithCancel(context.Background())
}

func (w *Workbench) stopWorkspaceTrust() {
	if w.trust.cancel != nil {
		w.trust.cancel()
	}
	w.trust = workspaceTrust{}
	w.gitGen++
	w.gitReady, w.gitEnv = false, gitEnv{}
}

func (w *Workbench) trustGuard() func() error {
	ctx, id := w.trust.ctx, w.trust.id
	return func() error {
		if ctx == nil {
			return gitx.ErrWorkspaceChanged
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		return id.Validate()
	}
}

func (w *Workbench) searchGit() (string, []string, *gitx.WorkspaceIdentity) {
	if w.trust.ctx == nil || !w.gitReady {
		return "", nil, nil
	}
	id := w.trust.id
	return w.gitEnv.path, w.gitEnv.env, &id
}

func (w *Workbench) statusTrust(c *ui.Context, p *theme.Palette) {
	if w.ws == nil {
		return
	}
	label, icon := locales.WorkspaceTrustRestricted(), icons.Warning
	if w.trust.ctx != nil {
		label, icon = locales.WorkspaceTrustTrusted(), icons.Check
	}
	statusButton(c.Key("workspace-trust"), p, label, locales.WorkspaceTrustTitle(), func() {
		ui.Icon(c, icon).FontSize(theme.IconSmall)
		ui.Text(c, label)
	}).OnClick(w.manageWorkspaceTrust)
}

func (w *Workbench) manageWorkspaceTrust() {
	if w.ws == nil || w.trust.changing {
		return
	}
	if w.trust.ctx != nil {
		ws := w.ws
		w.ask = &askRequest{title: locales.WorkspaceTrustRevoke(), body: locales.WorkspaceTrustRevokeHint(),
			confirm: locales.WorkspaceTrustRevoke(), open: true, do: func() {
				if ws == w.ws {
					w.revokeWorkspaceTrust()
				}
			}}
		return
	}
	ws := w.ws
	w.trust.changing = true
	go func() {
		id, err := gitx.InspectWorkspace(ws.Root())
		w.update(func() {
			if ws != w.ws {
				return
			}
			w.trust.changing = false
			if err != nil {
				w.reportTrustError(err)
				return
			}
			w.askWorkspaceTrust(id)
		})
	}()
}

// askWorkspaceTrust asks whether to trust the open workspace of id; Cancel
// has the focus and keeps it restricted.
func (w *Workbench) askWorkspaceTrust(id gitx.WorkspaceIdentity) {
	ws := w.ws
	w.ask = &askRequest{title: locales.WorkspaceTrustTitle(), body: trustDescription(id),
		confirm: locales.WorkspaceTrustTitle(), open: true, do: func() {
			if ws == w.ws && !w.trust.changing {
				w.saveWorkspaceTrust(id)
			}
		}}
}

func trustDescription(id gitx.WorkspaceIdentity) string {
	lines := []string{locales.WorkspaceTrustHint(), "", locales.WorkspaceTrustFolder(id.Workspace.Path)}
	if id.Worktree.Path != "" {
		lines = append(lines, locales.WorkspaceTrustWorktree(id.Worktree.Path), locales.WorkspaceTrustMetadata(id.GitDir.Path))
		if id.CommonDir != id.GitDir {
			lines = append(lines, locales.WorkspaceTrustSharedMetadata(id.CommonDir.Path))
		}
	}
	return strings.Join(lines, "\n")
}

func (w *Workbench) saveWorkspaceTrust(id gitx.WorkspaceIdentity) {
	ws, dir := w.ws, w.stateDir()
	w.trust.changing = true
	go func() {
		err := session.SaveWorkspaceTrust(dir, id)
		w.update(func() {
			if ws != w.ws {
				return
			}
			w.trust.changing = false
			if err != nil {
				w.reportTrustError(err)
				return
			}
			delete(w.revokedTrust, id.Workspace.Path)
			w.stopWorkspaceTrust()
			w.allowWorkspace(id)
			w.detectGit()
			w.startIndex()
			w.dropResults()
		})
	}()
}

func (w *Workbench) revokeWorkspaceTrust() {
	if w.ws == nil || w.trust.ctx == nil || w.trust.changing {
		return
	}
	ws, dir := w.ws, w.stateDir()
	if w.revokedTrust == nil {
		w.revokedTrust = make(map[string]bool)
	}
	w.revokedTrust[ws.Root()] = true
	w.stopWorkspaceTrust()
	w.stopLSP()
	w.closeRepo()
	for _, term := range slices.Clone(w.term.sessions) {
		if term.autoRoot == ws.Root() {
			w.dropSession(term)
		}
	}
	w.dropResults()
	w.startIndex()
	w.trust.changing = true
	go func() {
		err := session.RevokeWorkspaceTrust(dir, ws.Root())
		w.update(func() {
			if ws != w.ws {
				return
			}
			w.trust.changing = false
			if err != nil {
				w.reportTrustError(err)
			}
		})
	}()
}

func (w *Workbench) reportTrustError(err error) {
	msg := locales.WorkspaceTrustFailed(err.Error())
	w.logf(outputApp, true, msg)
	w.toast(msg)
}
