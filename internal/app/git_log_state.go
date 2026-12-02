package app

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/locales"
)

const gitLogDebounce = 250 * time.Millisecond

type gitLogScrollMode uint8

const (
	gitLogScrollNone gitLogScrollMode = iota
	gitLogScrollRefresh
	gitLogScrollTop
	gitLogScrollCommit
)

type gitLogState struct {
	repo                                             *repoState
	repoGen                                          uint64
	historyDiff                                      *historyDiff
	historyLocal, historyPath, appliedFollowPath     string
	state                                            session.GitLog
	loaded, loading, more, dirty                     bool
	err                                              string
	generation, metadataGeneration, detailGeneration uint64
	cancel                                           context.CancelFunc
	offset                                           int
	commits                                          []gitx.LogCommit
	graph                                            []gitx.GraphRow
	graphWidth                                       float32
	exact, pinned                                    *gitx.LogCommit
	selected                                         ui.Selection[string]
	list                                             ui.ListState
	scroll                                           ui.ScrollState
	scrollMode                                       gitLogScrollMode
	scrollHash                                       string
	filter, pane, table                              ui.Handle
	focusFilter, focusTable, focused                 bool
	debounce                                         time.Time
	pushed                                           map[string]bool
	metadata                                         gitLogMetadata
	detail                                           gitx.CommitDetail
	detailHash, detailError                          string
	files                                            ui.Selection[string]
	fileList, branchesList                           ui.ListState
	collapsed                                        map[string]bool
	fileCollapsed                                    map[string]bool
	authorQuery                                      string
	menuKey, menuAction                              string
	menuCheck                                        *gitCommitCheck
	jumpExact                                        bool
	rewriteGeneration                                uint64
	rebaseStashed                                    bool
	rebase                                           *gitRebaseEditor
}

type gitLogMetadata struct {
	branches []gitx.Branch
	remotes  []gitx.Remote
	tags     []gitx.Tag
	authors  []gitx.Author
	email    string
}

func cloneGitLogState(f session.GitLog) session.GitLog {
	f.Refs, f.Authors, f.Paths = slices.Clone(f.Refs), slices.Clone(f.Authors), slices.Clone(f.Paths)
	return f
}

func gitLogStatesEqual(a, b session.GitLog) bool {
	return slices.Equal(a.Refs, b.Refs) && slices.Equal(a.Authors, b.Authors) && slices.Equal(a.Paths, b.Paths) &&
		a.Text == b.Text && a.Date == b.Date && a.Since == b.Since && a.Until == b.Until &&
		a.Head == b.Head && a.Regex == b.Regex && a.MatchCase == b.MatchCase && a.Follow == b.Follow &&
		a.FileTree == b.FileTree && a.BranchRatio == b.BranchRatio && a.DetailRatio == b.DetailRatio
}

func gitLogOptions(f session.GitLog, now time.Time) (gitx.LogOptions, error) {
	o := gitx.LogOptions{Refs: slices.Clone(f.Refs), Authors: slices.Clone(f.Authors), Paths: slices.Clone(f.Paths),
		Text: strings.TrimSpace(f.Text), Regex: f.Regex, MatchCase: f.MatchCase, Follow: f.Follow && gitLogCanFollow(f.Paths)}
	if f.Head {
		o.Scope = gitx.LogHead
	}
	switch f.Date {
	case "24h":
		o.Since = now.Add(-24 * time.Hour)
	case "7d":
		o.Since = now.AddDate(0, 0, -7)
	case "30d":
		o.Since = now.AddDate(0, 0, -30)
	case "custom":
		var err error
		o.Since, err = gitLogDate(f.Since, now.Location())
		if err != nil {
			return o, err
		}
		o.Until, err = gitLogDate(f.Until, now.Location())
		if err != nil || (!o.Since.IsZero() && !o.Until.IsZero() && o.Until.Before(o.Since)) {
			return o, errors.New(locales.GitLogInvalidDate())
		}
		if !o.Until.IsZero() {
			o.Until = o.Until.AddDate(0, 0, 1).Add(-time.Second)
		}
	}
	return o, nil
}

func gitLogDate(value string, loc *time.Location) (time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return time.Time{}, nil
	}
	d, err := time.ParseInLocation(time.DateOnly, strings.TrimSpace(value), loc)
	if err != nil {
		return time.Time{}, errors.New(locales.GitLogInvalidDate())
	}
	return d, nil
}

func gitLogCanFollow(paths []string) bool {
	return len(paths) == 1 && paths[0] != "." && !strings.HasSuffix(paths[0], "/")
}

func toggleGitLogValue(items []string, item string) []string {
	if i := slices.Index(items, item); i >= 0 {
		return slices.Concat(items[:i], items[i+1:])
	}
	return append(slices.Clone(items), item)
}

func (s *gitLogState) selectedCommits() []gitx.LogCommit {
	if s.pinned != nil && s.selected.Has(s.pinned.Hash) && !slices.ContainsFunc(s.commits, func(cm gitx.LogCommit) bool { return cm.Hash == s.pinned.Hash }) {
		if at := keyboardRows(&s.list); *at == 0 || s.selected.Len() == 1 {
			return []gitx.LogCommit{*s.pinned}
		}
	}
	var out []gitx.LogCommit
	for _, cm := range s.commits {
		if s.selected.Has(cm.Hash) {
			out = append(out, cm)
		}
	}
	return out
}

func gitLogPath(value string) (string, bool) {
	raw := strings.TrimSpace(value)
	rel := path.Clean(raw)
	if raw == "" || !utf8.ValidString(raw) || strings.ContainsAny(raw, "\x00\r\n\\") || strings.HasPrefix(rel, "/") || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	if rel != "." && strings.HasSuffix(raw, "/") {
		rel += "/"
	}
	return rel, true
}

func gitLogDateProblem(f session.GitLog) string {
	if _, err := gitLogOptions(f, time.Now()); err != nil {
		return err.Error()
	}
	return ""
}
