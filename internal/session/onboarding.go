package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

const (
	onboardingFile    = "onboarding.json"
	onboardingVersion = 1
)

type onboardingRecord struct {
	Version     int       `json:"version"`
	CompletedAt time.Time `json:"completedAt"`
}

// OnboardingDone reports whether the first-run flow was completed. When no
// session directory is configured, the flow is disabled.
func OnboardingDone(dir string) bool {
	if dir == "" {
		return true
	}
	data, err := os.ReadFile(filepath.Join(dir, onboardingFile))
	if err != nil {
		return false
	}
	var record onboardingRecord
	return json.Unmarshal(data, &record) == nil && record.Version == onboardingVersion && !record.CompletedAt.IsZero()
}

// MarkOnboardingDone records completion atomically when storage is configured.
func MarkOnboardingDone(dir string) error {
	if dir == "" {
		return nil
	}
	return writeJSON(filepath.Join(dir, onboardingFile), onboardingRecord{
		Version:     onboardingVersion,
		CompletedAt: time.Now().UTC().Truncate(time.Second),
	})
}
