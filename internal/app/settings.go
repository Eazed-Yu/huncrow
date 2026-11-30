package app

import (
	"context"
	"path/filepath"
	"slices"

	"github.com/egoist/mygo"

	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/locales"
)

const settingsFile = "settings.json"

func (w *Workbench) settingsPath() string { return filepath.Join(w.opts.UserData, settingsFile) }

// modeOf returns the appearance a theme setting asks for.
func modeOf(t settings.Theme) theme.Mode {
	switch t {
	case settings.Theme("light"):
		return theme.ModeLight
	case settings.Theme("dark"):
		return theme.ModeDark
	}
	return theme.ModeSystem
}

// themeSetting returns the theme setting of an appearance.
func themeSetting(m theme.Mode) settings.Theme {
	switch m {
	case theme.ModeLight:
		return settings.Theme("light")
	case theme.ModeDark:
		return settings.Theme("dark")
	}
	return settings.Theme("system")
}

// setLocale shows the app in the language of tag, which the user wrote in
// settings.json: a tag MyGo knows no language of changes nothing.
func setLocale(tag string) {
	defer func() { _ = recover() }()
	mygo.App.SetLocale(tag)
}

// saveSettings writes the settings to settings.json in the background.
func (w *Workbench) saveSettings() {
	if w.opts.UserData == "" {
		return
	}
	s := w.set
	s.FilesExclude = slices.Clone(s.FilesExclude)
	s.SearchExclude = slices.Clone(s.SearchExclude)
	path := w.settingsPath()
	go func() {
		err := settings.Save(path, s)
		w.update(func() {
			if err != nil {
				w.toast(locales.SettingsSaveFailed())
				return
			}
			// The first save may have made the directory to watch.
			w.watchSettings()
		})
	}()
}

// watchSettings follows settings.json, loading it again as it changes on
// disk, as the user edits it elsewhere. It does nothing while the
// directory is watched already, or is not there yet.
func (w *Workbench) watchSettings() {
	if w.opts.UserData == "" || w.watchingSettings {
		return
	}
	w.watchingSettings = true
	dir := w.opts.UserData
	go func() {
		ctx := context.Background()
		fw, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{
			Ignore: func(path string, isDir bool) bool { return path != "." && path != settingsFile },
		})
		if err != nil {
			w.update(func() { w.watchingSettings = false })
			return
		}
		defer fw.Close()
		for {
			events, err := fw.Next(ctx)
			if err != nil {
				w.update(func() { w.watchingSettings = false })
				return
			}
			for _, ev := range events {
				if ev.Path == settingsFile {
					w.update(w.reloadSettings)
					break
				}
			}
		}
	}()
}

// reloadSettings loads settings.json again in the background and applies
// it, unless a later load overtook it.
func (w *Workbench) reloadSettings() {
	w.settingsGen++
	gen := w.settingsGen
	path := w.settingsPath()
	go func() {
		s, warnings, err := settings.Load(path)
		w.update(func() {
			if gen != w.settingsGen {
				return
			}
			if err != nil {
				w.toast(locales.SettingsInvalid())
				return
			}
			if len(warnings) > 0 {
				w.toast(locales.SettingsInvalid())
			}
			w.applySettings(s)
		})
	}()
}

// applySettings makes s the settings: the appearance, the language, the
// editors' options, which the editors read as they build, and the files
// the tree hides, which opens the folder again.
func (w *Workbench) applySettings(s settings.Settings) {
	old := w.set
	w.set = s
	if m := modeOf(s.Theme); m != w.mode {
		w.mode = m
		mygo.Theme.SetSource(themeSource(m))
	}
	if s.Locale != old.Locale {
		setLocale(s.Locale)
	}
	if s.EditorWordWrap != old.EditorWordWrap {
		w.wrap = s.EditorWordWrap
	}
	if w.ws != nil && !slices.Equal(s.FilesExclude, old.FilesExclude) {
		w.openFolder(w.ws.Root())
	}
}
