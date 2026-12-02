package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/icons"
	"github.com/Licoy/huncrow/internal/lsp"
	"github.com/Licoy/huncrow/internal/lspinstall"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

func lspInstallProgressText(progress lspinstall.Progress) string {
	switch progress.Stage {
	case lspinstall.StageDownload:
		if progress.Total > 0 {
			percentage := int(100 * float64(min(max(progress.Done, 0), progress.Total)) / float64(progress.Total))
			return locales.LspInstallDownloadingPercent(percentage)
		}
		return locales.LspInstallDownloading()
	case lspinstall.StageVerify:
		return locales.LspInstallVerifying()
	case lspinstall.StageExtract:
		return locales.LspInstallExtracting()
	case lspinstall.StageInstall:
		return locales.LspInstallDependencies()
	}
	return ""
}

func (job lspInstallJob) text() string {
	switch {
	case job.finished:
		return locales.LspInstallRefreshing()
	case job.action == lspInstallRemove:
		return locales.LspInstallRemoving()
	case job.cancel == nil:
		return locales.LspInstallCanceling()
	case job.hasProgress:
		return lspInstallProgressText(job.progress)
	default:
		return locales.LspInstallPreparing()
	}
}

func lspInstallFailureText(failure lspInstallFailure) string {
	switch {
	case failure.err == nil, errors.Is(failure.err, context.Canceled):
		return ""
	case errors.Is(failure.err, lspinstall.ErrChecksum):
		return locales.LspInstallChecksumFailed()
	case failure.action == lspInstallRemove:
		return locales.LspInstallRemoveFailed()
	default:
		return locales.LspInstallFailed()
	}
}

func lspInstallReasonText(reason lspinstall.Reason) string {
	switch reason {
	case lspinstall.ReasonNeedsGo:
		return locales.LspInstallNeedsGo()
	case lspinstall.ReasonNeedsNode:
		return locales.LspInstallNeedsNode()
	case lspinstall.ReasonUnsupportedPlatform:
		return locales.LspInstallUnsupportedPlatform()
	}
	return ""
}

func lspInstallSize(bytes int64) string {
	units := [...]string{"B", "kB", "MB", "GB", "TB", "PB", "EB"}
	size := float64(bytes)
	unit := 0
	for size >= 1000 && unit < len(units)-1 {
		size /= 1000
		unit++
	}
	return fmt.Sprintf("%.0f %s", size, units[unit])
}

func (w *Workbench) lspInstallDetails(c *ui.Context, p *theme.Palette, spec lsp.ServerSpec) {
	s := w.lsp.install
	if s == nil || !spec.Builtin {
		return
	}
	key := "lsp-server-" + spec.Name
	server := s.snapshot.servers[spec.Name]
	if spec.Source == lsp.SourceInstalled {
		label := locales.LspInstallManaged(server.installed.Version)
		ui.Text(c.Key(key+"-managed"), label).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine().Tooltip(label)
	}
	if job, busy := s.jobs[spec.Name]; busy {
		label := job.text()
		ui.Text(c.Key(key+"-progress"), label).FontSize(theme.FontSmall).TextColor(p.AccentText).SingleLine().Tooltip(label)
		return
	}
	if failure := s.failures[spec.Name]; failure.err != nil {
		ui.Text(c.Key(key+"-error"), lspInstallFailureText(failure)).FontSize(theme.FontSmall).TextColor(p.Deleted).
			SingleLine().Tooltip(failure.err.Error())
	}
	if spec.Source != lsp.SourceUser {
		if reason := lspInstallReasonText(server.available.Reason); reason != "" {
			ui.Text(c.Key(key+"-unsupported"), reason).FontSize(theme.FontSmall).TextColor(p.Text2).SingleLine().Tooltip(reason)
		}
	}
}

func (w *Workbench) lspInstallButtons(c *ui.Context, spec lsp.ServerSpec, key string) {
	s := w.lsp.install
	if s == nil || !spec.Builtin {
		return
	}
	name := spec.Name
	server := s.snapshot.servers[name]
	job := s.jobs[name]
	actions := lspInstallActionsFor(spec, server, job)
	if actions&lspInstallCancel != 0 {
		IconButton{Icon: icons.Close, Label: locales.LspInstallCancel(), Disabled: job.cancel == nil}.
			Build(c.Key(key + "-cancel-install")).OnClick(func() { w.cancelLSPInstall(name) })
	}
	if actions&lspInstallRun != 0 {
		a := server.available
		label := locales.LspInstallLabel(name, a.Version)
		if a.Size > 0 {
			label = locales.LspInstallLabelWithSize(name, a.Version, lspInstallSize(a.Size))
		}
		IconButton{Icon: icons.Pull, Label: label}.Build(c.Key(key + "-install")).
			OnClick(func() { w.startLSPInstallAction(name, lspInstallRun) })
	}
	if actions&lspInstallUpdate != 0 {
		IconButton{Icon: icons.Refresh, Label: locales.LspInstallUpdateTo(server.available.Version)}.
			Build(c.Key(key + "-update")).OnClick(func() { w.startLSPInstallAction(name, lspInstallUpdate) })
	}
	if actions&lspInstallRemove != 0 {
		IconButton{Icon: icons.Delete, Label: locales.LspInstallUninstallServer(name), Danger: true}.
			Build(c.Key(key + "-uninstall")).OnClick(func() { w.confirmLSPUninstall(name) })
	}
}

func (w *Workbench) confirmLSPUninstall(name string) {
	w.ask = &askRequest{
		title: locales.LspInstallUninstallConfirm(name), confirm: locales.LspInstallUninstall(), danger: true, open: true,
		do: func() { w.startLSPInstallAction(name, lspInstallRemove) },
	}
}

func (w *Workbench) openLSPSettings() {
	w.openSettingsPage()
	w.page.cat, w.page.filter = catLSP, ""
}

func (w *Workbench) statusLSPInstall(c *ui.Context, p *theme.Palette) {
	s := w.lsp.install
	if s == nil || len(s.jobs) == 0 {
		return
	}
	var jobs []string
	for _, name := range slices.Sorted(maps.Keys(s.jobs)) {
		jobs = append(jobs, locales.LspInstallStatus(name, s.jobs[name].text()))
	}
	label := jobs[0]
	if len(jobs) > 1 {
		label = locales.LspInstallStatusMore(label, len(jobs)-1)
	}
	statusButton(c.Key("status-lsp-install"), p, label, strings.Join(jobs, "\n"), func() {
		ui.Spinner(c).FontSize(theme.IconSmall).TextColor(p.AccentText)
		ui.Text(c, label).SingleLine().MinWidth(0)
	}).MinWidth(0).Shrink(1).OnClick(w.openLSPSettings)
}
