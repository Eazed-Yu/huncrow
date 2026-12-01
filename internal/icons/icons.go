// Package icons embeds the action icons: Remix Icon 4.8.0 (Apache-2.0, see
// resources/licenses/remixicon-LICENSE), as the npm package remixicon@4.8.0
// ships them. Only the icons the workbench uses are embedded, under
// semantic names.
//
// The SVGs fill with currentColor, so ui.Icon draws them in the text color
// it inherits, or the one TextColor gives it, as high as its FontSize.
package icons

import (
	"embed"

	"github.com/egoist/mygo/ui"
)

//go:embed svg/*.svg
var files embed.FS

func load(name string) *ui.SVG {
	data, err := files.ReadFile("svg/" + name + ".svg")
	if err != nil {
		panic("icons: " + err.Error())
	}
	return ui.MustParseSVG(data)
}

// Rail and panels.
var (
	Files    = load("file-copy-2-line")
	Search   = load("search-line")
	Git      = load("git-branch-line")
	Terminal = load("terminal-line")
	Settings = load("settings-3-line")
)

// Title bar.
var (
	Project = load("folder-3-line")
	Branch  = load("git-branch-line")
	Update  = load("arrow-up-circle-line")
	GitHub  = load("github-line")
	Menu    = load("menu-line")
)

// Chevrons and arrows.
var (
	ChevronDown  = load("arrow-down-s-line")
	ChevronRight = load("arrow-right-s-line")
	ArrowLeft    = load("arrow-left-line")
	ArrowRight   = load("arrow-right-line")
)

// Actions.
var (
	NewFile     = load("file-add-line")
	NewFolder   = load("folder-add-line")
	CollapseAll = load("contract-up-down-line")
	Refresh     = load("refresh-line")
	Clear       = load("close-circle-line")
	More        = load("more-line")
	SplitEditor = load("layout-column-line")
	WordWrap    = load("text-wrap")
	Blame       = load("git-commit-line")
	Close       = load("close-line")
	Add         = load("add-line")
	Maximize    = load("fullscreen-line")
	Restore     = load("fullscreen-exit-line")
	Edit        = load("edit-line")
	Delete      = load("delete-bin-line")
	Copy        = load("clipboard-line")
	CodeFile    = load("file-code-line")
	Pin         = load("pushpin-line")
	Focus       = load("focus-3-line")
	Sun         = load("sun-line")
	Moon        = load("moon-line")
	Computer    = load("computer-line")
	Translate   = load("translate-2")
	FontFamily  = load("font-size")
	Preview     = load("eye-line")
	Code        = load("code-s-slash-line")
	Indent      = load("indent-increase")
	Newline     = load("corner-down-left-line")
	Save        = load("save-line")
)

// Status and placeholders.
var (
	Error      = load("close-circle-line")
	Warning    = load("error-warning-line")
	Session    = load("terminal-box-line")
	FolderOpen = load("folder-open-line")
	Brand      = load("quill-pen-line")
	Info       = load("information-line")
	Recent     = load("history-line")
)

// Notices of the editor, for files it does not edit.
var (
	Image    = load("image-line")
	Binary   = load("file-forbid-line")
	TooLarge = load("file-warning-line")
)

// Search.
var (
	Replace       = load("exchange-line")
	ReplaceInFile = load("find-replace-line")
	ReplaceAll    = load("check-double-line")
	Exclude       = load("subtract-line")
)

// Git.
var (
	Push      = load("upload-2-line")
	Pull      = load("download-2-line")
	Sync      = load("loop-left-line")
	Check     = load("check-line")
	Minus     = load("subtract-line")
	Discard   = load("arrow-go-back-line")
	OpenFile  = load("file-text-line")
	Commit    = load("git-commit-line")
	Remote    = load("cloud-line")
	Repo      = load("git-repository-line")
	NewBranch = load("add-line")
	Diff      = load("file-transfer-line")
)

// LSP and completion kinds.
var (
	LSPReady      = load("checkbox-circle-line")
	KindFunction  = load("function-line")
	KindVariable  = load("brackets-line")
	KindField     = load("price-tag-3-line")
	KindKeyword   = load("key-2-line")
	KindSnippet   = load("code-box-line")
	KindModule    = load("box-3-line")
	KindType      = load("braces-line")
	KindInterface = load("node-tree")
	KindConstant  = load("hashtag")
	KindText      = load("text")
)
