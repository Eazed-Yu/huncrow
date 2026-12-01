package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/app"
	"github.com/Licoy/huncrow/internal/fonts"
	"github.com/Licoy/huncrow/internal/langpack"
	"github.com/Licoy/huncrow/internal/theme"
	"github.com/Licoy/huncrow/internal/workspace"
	"github.com/Licoy/huncrow/locales"
)

func main() {
	if err := fonts.Register(); err != nil {
		log.Fatal(err)
	}
	if dir := os.Getenv("HUNCROW_USER_DATA"); dir != "" {
		mygo.App.SetPath(mygo.PathUserData, dir)
	}
	dataDir := userData()
	var langPackDir string
	if dataDir != "" {
		langPackDir = filepath.Join(dataDir, "locales")
	}
	packs, langPackErr := loadLanguagePacks(langPackDir)
	if langPackErr != nil {
		log.Printf("language packs: %v", langPackErr)
	}
	mygo.Use(native.New(updater.Options{}))
	mygo.App.WhenReady(func() {
		wb := app.New(app.Options{
			UserData:    dataDir,
			StateDir:    stateDir(dataDir),
			CacheDir:    cacheDir(),
			HomeDir:     homeDir(),
			Environ:     os.Environ,
			Trasher:     trasher{},
			Watcher:     watchFiles,
			Updates:     appUpdates{},
			LangPacks:   packs,
			LangPackDir: langPackDir,
			LangPackErr: langPackErr,
			// HUNCROW_OPEN opens a folder as the window opens, for
			// development and automation.
			Open: os.Getenv("HUNCROW_OPEN"),
		})
		devTools := mygo.DevToolsDisabled
		if os.Getenv("HUNCROW_DEVTOOLS") != "" {
			devTools = mygo.DevToolsEnabled
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:                locales.AppName(),
			Width:                theme.WindowWidth,
			Height:               theme.WindowHeight,
			MinWidth:             theme.WindowMinWidth,
			MinHeight:            theme.WindowMinHeight,
			StateKey:             "main",
			TitleBarStyle:        mygo.TitleBarHidden,
			TrafficLightPosition: &mygo.Point{X: int(theme.Space14), Y: int(theme.Space14)},
			BackgroundColor:      theme.WindowBackground(),
			Content:              ui.View(wb.View),
			Page:                 mygo.PageOptions{DevTools: devTools},
		})
		wb.Attach(win)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func loadLanguagePacks(dir string) (langpack.Result, error) {
	result, err := langpack.Load(dir, locales.Files(), "en", locales.Catalog.Languages())
	if err != nil || len(result.Packs) == 0 {
		return result, err
	}
	if err := locales.Catalog.Add(result.FS()); err != nil {
		result.Packs = nil
		return result, err
	}
	return result, nil
}

type appUpdates struct{}

func (appUpdates) Enabled() bool             { return mygo.Updater.Enabled() }
func (appUpdates) Check()                    { updater.CheckForUpdates() }
func (appUpdates) Available() string         { return updater.AvailableVersion() }
func (appUpdates) OnChange(fn func()) func() { return updater.OnChange(fn) }

// userData is the application data directory, with the automation
// override applied to both the workbench and its plugins.
func userData() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Print(err)
		return ""
	}
	return dir
}

// cacheDir is the directory of the app's caches: beside the settings of
// HUNCROW_USER_DATA, else the app's.
func cacheDir() string {
	if dir := os.Getenv("HUNCROW_USER_DATA"); dir != "" {
		return filepath.Join(dir, "cache")
	}
	dir, err := mygo.App.Path(mygo.PathCache)
	if err != nil {
		log.Print(err)
		return ""
	}
	return dir
}

// stateDir is the directory of workspace state and recent folders.
func stateDir(userData string) string {
	if userData == "" {
		return ""
	}
	return filepath.Join(userData, "state")
}

// homeDir returns the user's home directory for terminal working directories
// and tilde path formatting.
func homeDir() string {
	dir, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return dir
}

// trasher moves the workspace's entries to the system's trash.
type trasher struct{}

func (trasher) Trash(path string) error { return mygo.Shell.TrashItem(path) }

// watchFiles watches a directory of the workspace with MyGo's file
// watches.
func watchFiles(ctx context.Context, dir string, o workspace.WatchOptions) (workspace.Watcher, error) {
	fw, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{Recursive: o.Recursive, Ignore: o.Ignore})
	if err != nil {
		return nil, watchError(err)
	}
	return fileWatcher{fw}, nil
}

type fileWatcher struct{ fw *mygo.FileWatcher }

func (w fileWatcher) Next(ctx context.Context) ([]workspace.WatchEvent, error) {
	events, err := w.fw.Next(ctx)
	if err != nil {
		return nil, watchError(err)
	}
	out := make([]workspace.WatchEvent, 0, len(events))
	for _, ev := range events {
		op, ok := watchOps[ev.Op]
		if !ok {
			continue
		}
		out = append(out, workspace.WatchEvent{Op: op, Path: ev.Path, OldPath: ev.OldPath, IsDir: ev.IsDir})
	}
	return out, nil
}

func (w fileWatcher) Close() error { return w.fw.Close() }

// watchOps are the workspace's operations of MyGo's file events.
var watchOps = map[mygo.FileOp]workspace.ChangeOp{
	mygo.FileCreate: workspace.Created,
	mygo.FileWrite:  workspace.Modified,
	mygo.FileRemove: workspace.Removed,
	mygo.FileRename: workspace.Renamed,
	mygo.FileHint:   workspace.Hint,
}

// watchError is the workspace's error of a watch's: ErrWatchLimit as the
// workspace's, which then watches the folders open in the tree.
func watchError(err error) error {
	if errors.Is(err, mygo.ErrWatchLimit) {
		return errors.Join(workspace.ErrWatchLimit, err)
	}
	return err
}
