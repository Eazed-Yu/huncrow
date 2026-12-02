package app

import (
	"path"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
)

type gitChangeRow struct {
	path, name string
	depth      int
	file       gitx.FileStatus
	files      []gitx.FileStatus
}

func (r gitChangeRow) directory() bool { return r.files != nil }

type gitChangeDir struct {
	dirs  map[string]*gitChangeDir
	files []gitx.FileStatus
	all   []gitx.FileStatus
}

func gitChangeRows(files []gitx.FileStatus, tree bool, collapsed map[string]bool) []gitChangeRow {
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b gitx.FileStatus) int { return strings.Compare(a.Path, b.Path) })
	var rows []gitChangeRow
	if !tree {
		for _, f := range files {
			rows = append(rows, gitChangeRow{path: f.Path, name: path.Base(f.Path), file: f})
		}
		return rows
	}
	root := &gitChangeDir{}
	for _, f := range files {
		dir := root
		if name := path.Dir(f.Path); name != "." {
			for component := range strings.SplitSeq(name, "/") {
				if dir.dirs == nil {
					dir.dirs = make(map[string]*gitChangeDir)
				}
				if dir.dirs[component] == nil {
					dir.dirs[component] = &gitChangeDir{}
				}
				dir = dir.dirs[component]
				dir.all = append(dir.all, f)
			}
		}
		dir.files = append(dir.files, f)
	}
	return appendGitChangeRows(rows, root, "", 0, collapsed)
}

func appendGitChangeRows(rows []gitChangeRow, node *gitChangeDir, parent string, depth int, collapsed map[string]bool) []gitChangeRow {
	names := make([]string, 0, len(node.dirs))
	for name := range node.dirs {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		dir := node.dirs[name]
		for len(dir.files) == 0 && len(dir.dirs) == 1 {
			for next, child := range dir.dirs {
				name, dir = name+"/"+next, child
			}
		}
		rel := path.Join(parent, name)
		rows = append(rows, gitChangeRow{path: rel, name: name, depth: depth, files: dir.all})
		if !collapsed[rel] {
			rows = appendGitChangeRows(rows, dir, rel, depth+1, collapsed)
		}
	}
	for _, f := range node.files {
		rows = append(rows, gitChangeRow{path: f.Path, name: path.Base(f.Path), depth: depth, file: f})
	}
	return rows
}

func gitDirectoryCheck(files []gitx.FileStatus) ui.CheckState {
	state := checkOf(files[0])
	for _, f := range files[1:] {
		if checkOf(f) != state {
			return ui.CheckMixed
		}
	}
	return state
}

type gitChangeSelection struct {
	paths          map[string]bool
	anchor, cursor string
}

func (s *gitChangeSelection) choose(paths []string, i int, toggle, extend bool) {
	previous := s.cursor
	s.cursor = paths[i]
	if extend {
		anchor := slices.Index(paths, s.anchor)
		if anchor < 0 {
			anchor = slices.Index(paths, previous)
			if anchor < 0 {
				anchor = i
			}
			s.anchor = paths[anchor]
		}
		s.replace(paths[min(i, anchor) : max(i, anchor)+1])
		return
	}
	s.anchor = s.cursor
	if !toggle {
		s.replace(paths[i : i+1])
		return
	}
	if s.paths == nil {
		s.paths = make(map[string]bool)
	}
	if s.paths[s.cursor] {
		delete(s.paths, s.cursor)
	} else {
		s.paths[s.cursor] = true
	}
}

func (s *gitChangeSelection) replace(paths []string) {
	s.paths = make(map[string]bool, len(paths))
	for _, p := range paths {
		s.paths[p] = true
	}
}

func (s *gitChangeSelection) retain(files map[string]gitx.FileStatus) {
	for p := range s.paths {
		if _, ok := files[p]; !ok {
			delete(s.paths, p)
		}
	}
	if _, ok := files[s.anchor]; !ok {
		s.anchor = ""
	}
	if _, ok := files[s.cursor]; !ok {
		s.cursor = ""
	}
}

type gitChangeCapabilities struct {
	stage, unstage, diff, open, rollback, reveal, ignore, extension, delete bool
}

func gitCapabilities(files []gitx.FileStatus) gitChangeCapabilities {
	var cap gitChangeCapabilities
	for _, f := range files {
		untracked := f.Index == '?'
		cap.stage = cap.stage || !f.Conflict && checkOf(f) != ui.CheckOn
		cap.unstage = cap.unstage || !f.Conflict && !untracked && f.Index != '.'
		cap.diff = cap.diff || !f.Submodule
		cap.open = cap.open || (!f.Submodule && (f.Conflict || gitChangeHasWorktree(f)))
		cap.rollback = cap.rollback || !f.Conflict
		cap.reveal = cap.reveal || gitChangeHasWorktree(f)
		cap.ignore = cap.ignore || untracked
		cap.extension = cap.extension || untracked && path.Ext(f.Path) != "" && path.Ext(f.Path) != "."
		cap.delete = cap.delete || untracked
	}
	return cap
}

func gitChangeHasWorktree(f gitx.FileStatus) bool {
	return f.Worktree != 'D' && (f.Index != 'D' || f.Worktree != '.')
}
