package app

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/locales"
)

// rebuildAppMenu installs the macOS application menu bar, including
// File > Open Recent derived from session.Recent. Non-macOS platforms keep
// no native menu bar (matching MyGo's defaultMenu).
func (w *Workbench) rebuildAppMenu() {
	if w.goos != "darwin" || !mygo.App.IsReady() {
		return
	}
	var recentItems []*mygo.MenuItem
	if len(w.recentFolders) == 0 {
		recentItems = []*mygo.MenuItem{
			{Label: locales.MenuNoRecent(), Disabled: true},
		}
	} else {
		for _, entry := range w.recentFolders {
			path := entry.Path
			recentItems = append(recentItems, &mygo.MenuItem{
				Label:    filepath.Base(path),
				Subtitle: tildePath(path, w.opts.HomeDir),
				Disabled: entry.Missing,
				Click: func(*mygo.MenuItem, *mygo.Window) {
					w.update(func() { w.openFolder(path) })
				},
			})
		}
	}
	recentItems = append(recentItems,
		mygo.Separator(),
		&mygo.MenuItem{
			Label:    locales.ActionClearRecent(),
			Disabled: len(w.recentFolders) == 0,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				w.update(w.clearRecent)
			},
		},
	)

	fileItems := []*mygo.MenuItem{
		{
			Label:       locales.ActionOpenFolderEllipsis(),
			Accelerator: menuAccel(w.shortcut("folder.open")),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				w.update(w.chooseFolder)
			},
		},
		{
			Label:   locales.MenuOpenRecent(),
			Submenu: recentItems,
		},
		mygo.Separator(),
		{
			Label:    locales.ActionCloseFolder(),
			Disabled: w.ws == nil,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				w.update(w.closeFolder)
			},
		},
		mygo.Separator(),
		{
			Label:       locales.ActionFileSave(),
			Accelerator: menuAccel(w.shortcut("file.save")),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				w.update(w.saveActive)
			},
		},
		{
			Label:       locales.ActionFileSaveAll(),
			Accelerator: menuAccel(w.shortcut("file.saveAll")),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				w.update(w.saveAll)
			},
		},
		mygo.Separator(),
		{
			Label:       locales.ActionTabClose(),
			Accelerator: menuAccel(w.shortcut("tab.close")),
			Click: func(*mygo.MenuItem, *mygo.Window) {
				w.update(w.closeActive)
			},
		},
	}

	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: locales.MenuFile(), Submenu: fileItems},
		{Role: mygo.RoleEditMenu},
		{Label: locales.MenuView(), Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleToggleFullScreen},
		}},
		{Role: mygo.RoleWindowMenu},
	})
	mygo.App.SetMenu(menu)
}

// menuAccel formats a single-key Shortcut in MyGo's native menu accelerator
// syntax (e.g. "Cmd+O", "Alt+Cmd+S"). Multi-key chords return "".
func menuAccel(s Shortcut) string {
	if !s.Single {
		return ""
	}
	keyName := menuKeyName(s.Key)
	if keyName == "" {
		return ""
	}
	var parts []string
	if s.Mods&ui.Ctrl != 0 {
		parts = append(parts, "Ctrl")
	}
	if s.Mods&ui.Alt != 0 {
		parts = append(parts, "Alt")
	}
	if s.Mods&ui.Shift != 0 {
		parts = append(parts, "Shift")
	}
	if s.Mods&ui.Super != 0 {
		parts = append(parts, "Cmd")
	}
	parts = append(parts, keyName)
	return strings.Join(parts, "+")
}

func menuKeyName(k ui.Key) string {
	code, ok := keyCodes[k]
	if !ok {
		return ""
	}
	switch code {
	case "enter":
		return "Return"
	case "escape":
		return "Escape"
	case "tab":
		return "Tab"
	case "space":
		return "Space"
	case "backspace":
		return "Backspace"
	case "delete":
		return "Delete"
	case "up":
		return "Up"
	case "down":
		return "Down"
	case "left":
		return "Left"
	case "right":
		return "Right"
	case "home":
		return "Home"
	case "end":
		return "End"
	case "pageup":
		return "PageUp"
	case "pagedown":
		return "PageDown"
	}
	return strings.ToUpper(code)
}
