package app

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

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

func lspInstallButtonLabel(name string, available lspinstall.Availability) string {
	if available.Size > 0 {
		return locales.LspInstallLabelWithSize(name, available.Version, lspInstallSize(available.Size))
	}
	return locales.LspInstallLabel(name, available.Version)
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
	hasLSP, hasAI := false, false
	for _, name := range slices.Sorted(maps.Keys(s.jobs)) {
		if isAIAdapter(name) {
			hasAI = true
		} else {
			hasLSP = true
		}
		jobs = append(jobs, locales.LspInstallStatus(name, s.jobs[name].text()))
	}
	label := jobs[0]
	if len(jobs) > 1 {
		label = locales.LspInstallStatusMore(label, len(jobs)-1)
	}
	onClick := w.openLSPSettings
	if hasAI && !hasLSP {
		onClick = w.openAISettings
	}
	statusButton(c.Key("status-lsp-install"), p, label, strings.Join(jobs, "\n"), func() {
		ui.Spinner(c).FontSize(theme.IconSmall).TextColor(p.AccentText)
		ui.Text(c, label).SingleLine().MinWidth(0)
	}).MinWidth(0).Shrink(1).OnClick(onClick)
}
