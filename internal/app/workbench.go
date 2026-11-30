// Package app is Huncrow's native UI: the workbench and its components.
package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

// leftView is the view the left panel shows.
type leftView int

const (
	viewFiles leftView = iota
	viewSearch
	viewGit
)

// Sections of the bottom panel, the indexes of its pills.
const (
	sectionTerminal = iota
	sectionProblems
	sectionOutput
)

// Placeholders until the workspace, Git and editor land (M1–M3).
const (
	placeholderProject    = "huncrow"
	placeholderBranch     = "main"
	placeholderGitChanges = 4
)

// Workbench is the state of the main window. Its methods run on the main
// thread.
type Workbench struct {
	mode theme.Mode

	view     leftView
	leftOpen bool
	// leftWidth and bottomHeight are the panels' sizes, kept while they
	// are hidden.
	leftWidth float32

	bottomOpen   bool
	bottomHeight float32
	section      int
}

// New returns the workbench as a new window opens it: the files view and
// the terminal showing, following the system's appearance.
func New() *Workbench {
	return &Workbench{
		leftOpen:     true,
		leftWidth:    theme.LeftPanelWidth,
		bottomOpen:   true,
		bottomHeight: theme.BottomPanelHeight,
	}
}

// View builds the window's content.
func (w *Workbench) View(c *ui.Context) {
	p := theme.Apply(c, w.mode)
	w.shortcuts(c)
	ui.Column(c).Fill().AlignItems(ui.Stretch).Children(func() {
		w.titleBar(c, p)
		ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			w.rail(c, p)
			if w.leftOpen {
				split := Splitter{
					Value: &w.leftWidth, Min: theme.LeftPanelMin, Max: theme.LeftPanelMax,
					Reset: theme.LeftPanelWidth, Label: locales.ResizeLeftPanel(),
				}
				w.leftPanel(c, p, split.Size())
				split.Build(c.Key("split-left"))
			}
			w.center(c, p)
		})
		w.statusBar(c, p)
	})
}

// shortcuts declares the window's shortcuts.
func (w *Workbench) shortcuts(c *ui.Context) {
	on := func(s Shortcut, fn func()) { c.OnWindowShortcut(s.Mods, s.Key, fn) }
	on(keyToggleLeftPanel, func() { w.leftOpen = !w.leftOpen })
	on(keyToggleBottomPanel, func() { w.bottomOpen = !w.bottomOpen })
	on(keyToggleTerminal, w.toggleTerminal)
	on(keyViewFiles, func() { w.showView(viewFiles) })
	on(keyViewSearch, func() { w.showView(viewSearch) })
	on(keyViewGit, func() { w.showView(viewGit) })
}

// pickView is a click on a view's rail button: it shows the view in the
// left panel, or hides the panel when it shows it already.
func (w *Workbench) pickView(v leftView) {
	if w.leftOpen && w.view == v {
		w.leftOpen = false
		return
	}
	w.showView(v)
}

func (w *Workbench) showView(v leftView) { w.view, w.leftOpen = v, true }

// toggleTerminal shows the terminal in the bottom panel, or hides the
// panel when it shows the terminal already.
func (w *Workbench) toggleTerminal() {
	if w.bottomOpen && w.section == sectionTerminal {
		w.bottomOpen = false
		return
	}
	w.bottomOpen, w.section = true, sectionTerminal
}

// setMode switches the appearance, and the app's with it, so that the
// window's controls and menus follow too.
func (w *Workbench) setMode(m theme.Mode) {
	w.mode = m
	src := mygo.ThemeSystem
	switch m {
	case theme.ModeLight:
		src = mygo.ThemeLight
	case theme.ModeDark:
		src = mygo.ThemeDark
	}
	mygo.Theme.SetSource(src)
}
