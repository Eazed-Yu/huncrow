package session

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOnboardingCompletion(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "new", "state")
	if OnboardingDone(dir) {
		t.Fatal("OnboardingDone() reports completion before the marker exists")
	}
	if err := MarkOnboardingDone(dir); err != nil {
		t.Fatal(err)
	}
	if !OnboardingDone(dir) {
		t.Fatal("OnboardingDone() did not recognize a written marker")
	}
	data, err := os.ReadFile(filepath.Join(dir, onboardingFile))
	if err != nil {
		t.Fatal(err)
	}
	var record struct {
		Version     int    `json:"version"`
		CompletedAt string `json:"completedAt"`
	}
	if err := json.Unmarshal(data, &record); err != nil || record.Version != 1 {
		t.Fatalf("completion marker = %q, %v, want version 1", data, err)
	}
	completedAt, err := time.Parse(time.RFC3339, record.CompletedAt)
	if err != nil || !strings.HasSuffix(record.CompletedAt, "Z") || completedAt.Format(time.RFC3339) != record.CompletedAt {
		t.Fatalf("completedAt = %q, %v, want an RFC3339 UTC timestamp", record.CompletedAt, err)
	}
}

func TestOnboardingRejectsDamagedMarker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, onboardingFile)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if OnboardingDone(dir) {
		t.Fatal("OnboardingDone() reports completion for a marker that cannot be read")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{
		`{"version":`, `null`, `{"version":1}`, `{"version":1,"completedAt":"n/a"}`,
		`{"version":2,"completedAt":"2024-08-01T00:00:00Z"}`,
	} {
		writeSessionFixture(t, path, source)
		if OnboardingDone(dir) {
			t.Errorf("OnboardingDone() reports completion for %q", source)
		}
	}
}

func TestOnboardingWithoutStorage(t *testing.T) {
	t.Chdir(t.TempDir())
	if !OnboardingDone("") {
		t.Fatal("OnboardingDone() should disable onboarding without a storage directory")
	}
	if err := MarkOnboardingDone(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(onboardingFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat(%q) = %v, want not exist", onboardingFile, err)
	}
}
