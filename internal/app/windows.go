package app

import (
	"runtime"
	"slices"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/cli"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// App owns the workbench windows and their shared platform options. It must
// only be used on the main thread.
type App struct {
	opts       Options
	makeWindow func(windowHost, Options, mygo.WindowOptions) *appWindow
	activate   func()
	quit       func()

	started  bool
	pending  []cli.Request
	windows  []*appWindow // oldest to most recently active
	opened   bool
	quitting *quitPlan
}

type windowHost interface {
	newWindow()
	openFolderInNewWindow(string)
	folderOpenElsewhere(*Workbench, string) bool
	isOnlyWindow() bool
	hasOtherWorkspace(*Workbench) bool
	isActive(*Workbench) bool
	requestQuit()
}

type windowSurface interface {
	Position() (int, int)
	Show()
	IsMinimized() bool
	Restore()
	Focus()
	OnFocus(func()) func()
	OnClosed(func()) func()
	Invalidate()
}

type windowWorkbench interface {
	startWindow(windowStartup)
	becameActive()
	hasWorkspace() bool
	hasFolder(string) bool
	openFolderWithFiles(string, []cli.Target, bool)
	openCLIFiles([]cli.Target)
	showMissingPaths([]string)
	showSkippedFolders([]string)
	canCloseImmediately() bool
	askQuitApproval(func(quitApproval), func())
	shutdown()
}

type appWindow struct {
	win windowSurface
	wb  windowWorkbench
}

type windowStartup struct {
	first, restoreRecent, skipStandaloneRecovery bool
}

// NewApp creates the window manager without creating any native windows.
func NewApp(opts Options) *App {
	a := &App{opts: opts, makeWindow: makeWorkbenchWindow, activate: mygo.App.Focus, quit: mygo.App.Quit}
	if runtime.GOOS == "linux" {
		// The GTK application activation presents an arbitrary window.
		// Window.Focus already presents the specific target.
		a.activate = func() {}
	}
	mygo.App.OnBeforeQuit(a.beforeQuit)
	return a
}

// Start opens the first window and then handles any commands received during launch.
func (a *App) Start(req cli.Request) {
	a.started = true
	switch {
	case req.Empty() && req.NewWindow:
		a.focus(a.addWindow(windowStartup{skipStandaloneRecovery: true}))
	case req.Empty():
		if a.opts.Open == "" {
			a.addWindow(windowStartup{restoreRecent: true})
		} else {
			req.Folders = []string{a.opts.Open}
			a.route(req)
		}
	default:
		a.route(req)
	}
	for _, queued := range a.pending {
		a.route(queued)
	}
	a.pending = nil
}

// Open routes a command sent to the already running application.
func (a *App) Open(req cli.Request) {
	if !a.started {
		a.pending = append(a.pending, req)
		return
	}
	a.route(req)
}

func (a *App) route(req cli.Request) {
	var target *appWindow
	if !req.NewWindow && (req.ReuseWindow || len(req.Folders) == 0 && len(req.Files) == 0) {
		target = a.active()
	}
	if len(req.Folders) == 0 {
		if target == nil {
			target = a.addWindow(windowStartup{})
		}
		target.wb.openCLIFiles(req.Files)
	} else {
		target = a.routeFolders(req, target)
	}
	target.wb.showMissingPaths(req.Missing)
	target.win.Invalidate()
	a.focus(target)
}

func (a *App) routeFolders(req cli.Request, target *appWindow) *appWindow {
	reuse := req.ReuseWindow && !req.NewWindow
	for i, dir := range req.Folders {
		dir = canonicalFolder(dir)
		win := a.findFolder(dir)
		switchWorkspace := win == nil && target != nil && i == 0
		if win == nil {
			if i == 0 {
				win = target
			}
			if win == nil {
				win = a.addWindow(windowStartup{})
			}
		}
		if i == 0 {
			target = win
			win.wb.openFolderWithFiles(dir, req.Files, switchWorkspace)
			if reuse {
				win.wb.showSkippedFolders(req.Folders[1:])
				break
			}
		} else {
			win.wb.openFolderWithFiles(dir, nil, false)
		}
	}
	return target
}

func (a *App) findFolder(dir string) *appWindow {
	for i := len(a.windows) - 1; i >= 0; i-- {
		if w := a.windows[i]; w.wb.hasFolder(dir) {
			return w
		}
	}
	return nil
}

func (a *App) folderOpenElsewhere(w *Workbench, dir string) bool {
	other := a.findFolder(dir)
	return other != nil && other.wb != w
}

func (a *App) newWindow() { a.focus(a.addWindow(windowStartup{})) }

func (a *App) openFolderInNewWindow(dir string) {
	a.route(cli.Request{Folders: []string{dir}, NewWindow: true})
}

func (a *App) isOnlyWindow() bool { return len(a.windows) == 1 }

func (a *App) hasOtherWorkspace(w *Workbench) bool {
	return slices.ContainsFunc(a.windows, func(other *appWindow) bool {
		return other.wb != w && other.wb.hasWorkspace()
	})
}

func (a *App) isActive(w *Workbench) bool {
	active := a.active()
	return active != nil && active.wb == w
}

func (a *App) active() *appWindow {
	if len(a.windows) == 0 {
		return nil
	}
	return a.windows[len(a.windows)-1]
}

func (a *App) didFocus(w *appWindow) {
	i := slices.Index(a.windows, w)
	if i < 0 || w == a.active() {
		return
	}
	copy(a.windows[i:], a.windows[i+1:])
	a.windows[len(a.windows)-1] = w
	w.wb.becameActive()
}

func (a *App) focus(w *appWindow) {
	if w.win.IsMinimized() {
		w.win.Restore()
	}
	w.win.Focus()
	a.didFocus(w)
	a.activate()
}

func (a *App) addWindow(startup windowStartup) *appWindow {
	startup.first = !a.opened
	a.opened = true
	opts := windowOptions(a.opts.DevTools)
	if startup.first {
		opts.StateKey = "main"
	} else if active := a.active(); active != nil {
		x, y := active.win.Position()
		opts.X, opts.Y = x+theme.WindowOffset, y+theme.WindowOffset
	}
	w := a.makeWindow(a, a.opts, opts)
	a.windows = append(a.windows, w)
	w.win.OnFocus(func() { a.didFocus(w) })
	w.win.OnClosed(func() {
		w.wb.shutdown()
		wasActive := w == a.active()
		a.windows = slices.DeleteFunc(a.windows, func(candidate *appWindow) bool { return candidate == w })
		if active := a.active(); wasActive && active != nil {
			active.wb.becameActive()
		}
		if plan := a.quitting; plan != nil {
			delete(plan.approvals, w)
			if plan.waiting == w {
				plan.waiting = nil
				a.advanceQuit(plan)
			}
		}
	})
	w.wb.startWindow(startup)
	w.wb.becameActive()
	w.win.Show()
	return w
}

func windowOptions(devTools mygo.DevTools) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:                locales.AppName(),
		Width:                theme.WindowWidth,
		Height:               theme.WindowHeight,
		MinWidth:             theme.WindowMinWidth,
		MinHeight:            theme.WindowMinHeight,
		TitleBarStyle:        mygo.TitleBarHidden,
		TrafficLightPosition: &mygo.Point{X: int(theme.Space14), Y: int(theme.Space14)},
		BackgroundColor:      theme.WindowBackground(),
		Page:                 mygo.PageOptions{DevTools: devTools},
	}
}

func makeWorkbenchWindow(host windowHost, opts Options, windowOpts mygo.WindowOptions) *appWindow {
	w := New(opts)
	w.host = host
	windowOpts.Content = ui.View(w.View)
	win := mygo.NewWindow(windowOpts)
	w.Attach(win)
	return &appWindow{win: win, wb: w}
}
