package app

import (
	"context"
	"errors"
	"net/mail"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"github.com/Licoy/huncrow/internal/gitx"
	"github.com/Licoy/huncrow/internal/session"
	"github.com/Licoy/huncrow/internal/settings"
	"github.com/Licoy/huncrow/locales"
)

const commitHistoryLimit = 50

type commitEditorState struct {
	loaded, loading, edited bool
	configSeq               uint64
	identity                gitx.Identity
	identityKnown           bool
	signDefault, signReady  bool
	template                string
	recent, local           []string
	cycle                   *commitHistoryNavigation
	optionsOpen             bool
	optionsForm             formDialog
	messagePicker           *commitMessagePicker
	amendDraft              string
	amendReading            bool
	amendTried              bool
	amendSeq                uint64
}

func (s *commitEditorState) closeRepo() {
	*s = commitEditorState{edited: s.edited, local: s.local, amendDraft: s.amendDraft, amendTried: s.amendTried}
}

func (g *gitState) commitAttemptStarted() {
	g.commitOptions.NoVerify = false
	g.commitEditor.optionsOpen, g.commitEditor.messagePicker = false, nil
}

func commitPreference(choice session.GitCommitChoice, fallback bool) bool {
	switch choice {
	case session.GitCommitOn:
		return true
	case session.GitCommitOff:
		return false
	default:
		return fallback
	}
}

func setCommitPreference(value bool) session.GitCommitChoice {
	if value {
		return session.GitCommitOn
	}
	return session.GitCommitOff
}

func (g *gitState) commitRequestOptions(s settings.Settings, now time.Time) gitx.CommitOptions {
	prefs, editor := g.commitOptions, &g.commitEditor
	o := gitx.CommitOptions{
		Amend: prefs.Amend, Author: strings.TrimSpace(prefs.Author), NoVerify: prefs.NoVerify,
		Signoff: commitPreference(prefs.Signoff, s.GitSignoff),
		Sign:    editor.signReady && commitPreference(prefs.Sign, editor.signDefault || s.GitCommitSign),
	}
	if prefs.Amend && prefs.AuthorNow {
		o.Date = now
	} else if prefs.Amend {
		o.Date = g.last.When
	}
	return o
}

func validCommitAuthor(author string) bool {
	author = strings.TrimSpace(author)
	if author == "" {
		return true
	}
	name, address, ok := strings.Cut(author, "<")
	if !ok || !strings.HasSuffix(address, ">") || strings.TrimSpace(name) == "" || strings.Count(author, "<")+strings.Count(author, ">") != 2 ||
		strings.ContainsAny(author, "\x00\r\n") {
		return false
	}
	email := strings.TrimSuffix(address, ">")
	parsed, err := mail.ParseAddress(email)
	return err == nil && parsed.Address == email
}

type commitEditorConfig struct {
	id                     gitx.Identity
	signDefault, signReady bool
	template               string
	recent                 []string
	idErr, signErr         error
	templateErr, recentErr error
}

func readCommitEditor(ctx context.Context, repo *gitx.Repo) commitEditorConfig {
	var result commitEditorConfig
	result.id, result.idErr = repo.Identity(ctx)
	result.signDefault, result.signReady, result.signErr = repo.SigningConfigured(ctx)
	result.template, result.templateErr = repo.CommitTemplate(ctx)
	result.recent, result.recentErr = repo.RecentMessages(ctx, commitHistoryLimit)
	return result
}

func (w *Workbench) loadCommitEditor() {
	g := &w.git
	editor := &g.commitEditor
	if g.repo == nil || editor.loaded || editor.loading {
		return
	}
	editor.loading = true
	editor.configSeq++
	gen, seq, ctx, repo := g.gen, editor.configSeq, g.ctx, g.repo
	go func() {
		result := readCommitEditor(ctx, repo)
		w.update(func() {
			if gen != g.gen || seq != editor.configSeq {
				return
			}
			editor.loading, editor.loaded = false, true
			if result.idErr == nil {
				editor.identityKnown, editor.identity = true, result.id
			}
			editor.signDefault, editor.signReady = result.signDefault, result.signReady
			editor.template, editor.recent = result.template, result.recent
			for _, err := range []error{result.idErr, result.signErr, result.templateErr, result.recentErr} {
				if err != nil && !errors.Is(err, context.Canceled) {
					w.logf(outputGit, true, locales.OutputGitCommandFailed("config", gitMessage(err)))
				}
			}
			g.fillCommitTemplate()
		})
	}()
}

func (g *gitState) fillCommitTemplate() {
	if !g.commitEditor.edited && !g.commitOptions.Amend && g.msg == "" {
		g.msg = g.commitEditor.template
	}
}

func (g *gitState) setCommitMessage(msg string) {
	g.msg = msg
	g.commitEditor.edited = true
	g.commitEditor.cycle = nil
}

func (w *Workbench) setCommitAmend(enabled bool) {
	g, editor := &w.git, &w.git.commitEditor
	if g.commitOptions.Amend == enabled {
		return
	}
	g.commitOptions.Amend = enabled
	editor.amendSeq++
	editor.amendReading, editor.amendTried = false, false
	editor.cycle = nil
	if enabled {
		editor.amendDraft = g.msg
		w.fillAmendMessage()
	} else {
		g.msg = editor.amendDraft
		editor.amendDraft = ""
		g.fillCommitTemplate()
	}
}

func (w *Workbench) fillAmendMessage() {
	g, editor := &w.git, &w.git.commitEditor
	if !g.commitOptions.Amend || !g.hasLast || g.repo == nil || editor.amendReading || editor.amendTried || strings.TrimSpace(g.msg) != "" {
		return
	}
	editor.amendReading, editor.amendTried = true, true
	gen, seq, repo, ctx := g.gen, editor.amendSeq, g.repo, g.ctx
	head, draft := g.last.Hash, g.msg
	go func() {
		detail, err := repo.CommitDetails(ctx, head)
		w.update(func() {
			if gen != g.gen || seq != editor.amendSeq {
				return
			}
			editor.amendReading = false
			if err != nil {
				w.gitFailed(err, "show")
				return
			}
			if g.last.Hash != head {
				editor.amendTried = false
				w.fillAmendMessage()
			} else if g.msg == draft {
				g.msg = gitCommitMessage(detail)
			}
		})
	}()
}

func (w *Workbench) cycleCommitMessage(step int) {
	if w.git.repo != nil && !w.git.integrationBlocked() {
		w.focusGitCommit()
		w.git.cycleCommitMessage(step)
	}
}

func (w *Workbench) invalidateCommitEditor() {
	s := &w.git.commitEditor
	s.configSeq++
	s.loaded, s.loading = false, false
	if w.leftOpen && w.view == viewGit {
		w.loadCommitEditor()
	}
}

// Alert only after an actual edit or an attempt to submit the author.
func commitAuthorRule(value *string) formRule {
	return formRule{value, func() string {
		if !validCommitAuthor(*value) {
			return locales.GitCommitAuthorInvalid()
		}
		return ""
	}}
}

func commitEditorChanged(in ui.Element, g *gitState) {
	in.OnChange(func() {
		g.commitEditor.edited = true
		g.commitEditor.cycle = nil
		g.commitEditor.amendSeq++
		g.commitEditor.amendReading, g.commitEditor.amendTried = false, true
	})
}
