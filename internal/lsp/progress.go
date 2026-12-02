package lsp

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"time"
)

const (
	maxWorkProgress    = 16
	progressReportRate = 200 * time.Millisecond
)

type workProgress struct {
	token any
	Progress
}

type progressUpdate struct {
	token      any
	Kind       string  `json:"kind"`
	Title      *string `json:"title"`
	Message    *string `json:"message"`
	Percentage *int    `json:"percentage"`
}

func (u progressUpdate) details(progress Progress) Progress {
	if u.Message != nil {
		progress.Message = truncateServerText(*u.Message)
	}
	if u.Percentage != nil && *u.Percentage >= 0 && *u.Percentage <= 100 {
		progress.Percentage = *u.Percentage
	}
	return progress
}

type languageStatusToken struct{}

func workDoneToken(raw json.RawMessage) any {
	if len(raw) != 0 && raw[0] == '"' {
		var token string
		if json.Unmarshal(raw, &token) == nil {
			// Keep the entire token's identity without retaining an unbounded string.
			return sha256.Sum256([]byte(token))
		}
	} else {
		var token *int64
		if json.Unmarshal(raw, &token) == nil && token != nil {
			return *token
		}
	}
	return nil
}

func (m *Manager) workDoneProgress(s *server, session *serverSession, raw json.RawMessage) {
	var params struct {
		Token json.RawMessage `json:"token"`
		Value progressUpdate  `json:"value"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		m.report(fmt.Errorf("lsp: decode progress: %w", err))
		return
	}
	params.Value.token = workDoneToken(params.Token)
	if params.Value.token != nil {
		m.updateProgress(s, session, params.Value)
	}
}

func (m *Manager) updateProgress(s *server, session *serverSession, update progressUpdate) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || s.activeSession != session {
		return
	}
	i := slices.IndexFunc(session.progress, func(item workProgress) bool { return item.token == update.token })
	switch update.Kind {
	case "begin":
		if update.Title == nil {
			return
		}
		item := workProgress{token: update.token, Progress: update.details(Progress{
			Title: truncateServerText(*update.Title), Percentage: -1,
		})}
		switch {
		case i >= 0:
			// A repeated begin (jdtls sends language/status Starting many
			// times) updates the same item and is coalesced like a report.
			if session.progress[i].Progress != item.Progress {
				session.progress[i] = item
				m.scheduleProgressReport(s, session)
			}
			return
		case len(session.progress) == maxWorkProgress:
			session.progress = append(slices.Delete(session.progress, 0, 1), item)
		default:
			session.progress = append(session.progress, item)
		}
	case "report":
		if i >= 0 {
			item := &session.progress[i]
			if details := update.details(item.Progress); details != item.Progress {
				item.Progress = details
				m.scheduleProgressReport(s, session)
			}
		}
		return
	case "end":
		if i < 0 {
			return
		}
		session.progress = slices.Delete(session.progress, i, i+1)
	default:
		return
	}
	m.publishProgress(s)
}

func (m *Manager) scheduleProgressReport(s *server, session *serverSession) {
	if session.progressTimer != nil {
		return
	}
	delay := time.Until(session.lastProgress.Add(progressReportRate))
	if delay <= 0 {
		m.publishProgress(s)
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(delay, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if s.activeSession == session && session.progressTimer == timer {
			m.publishProgress(s)
		}
	})
	session.progressTimer = timer
}

func (m *Manager) publishProgress(s *server) {
	session := s.activeSession
	session.stopProgressTimer()
	session.lastProgress = time.Now()
	s.status.Progress = s.progressSnapshot()
	m.publishStatus()
}

func (s *server) progressSnapshot() []Progress {
	session := s.activeSession
	if session == nil || len(session.progress) == 0 {
		return nil
	}
	result := make([]Progress, len(session.progress))
	for i, item := range session.progress {
		result[i] = item.Progress
	}
	return result
}

func (session *serverSession) stopProgressTimer() {
	if session.progressTimer != nil {
		session.progressTimer.Stop()
		session.progressTimer = nil
	}
}

// detachSession invalidates server events and clears progress with Manager.mu held.
func (m *Manager) detachSession(s *server) {
	session := s.activeSession
	if session == nil {
		return
	}
	s.activeSession = nil
	session.stopProgressTimer()
	if len(session.progress) != 0 {
		session.progress = nil
		s.status.Progress = nil
		m.publishStatus()
	}
}

func (m *Manager) languageStatus(s *server, session *serverSession, raw json.RawMessage) {
	var params struct {
		Type    string  `json:"type"`
		Message *string `json:"message"`
	}
	if err := json.Unmarshal(raw, &params); err != nil {
		m.report(fmt.Errorf("lsp: decode language status: %w", err))
		return
	}
	token := languageStatusToken{}
	switch params.Type {
	case "Starting":
		m.updateProgress(s, session, progressUpdate{token: token, Kind: "begin", Title: params.Message})
	case "Started", "ServiceReady":
		m.updateProgress(s, session, progressUpdate{token: token, Kind: "end"})
	case "Error":
		m.updateProgress(s, session, progressUpdate{token: token, Kind: "end"})
		if params.Message != nil {
			m.serverMessage(s, session, MessageError, *params.Message, true)
		}
	case "ProjectStatus":
		if params.Message != nil && (*params.Message == "WARNING" || *params.Message == "ERROR") {
			m.serverMessage(s, session, MessageWarning, *params.Message, true)
		}
	}
}
