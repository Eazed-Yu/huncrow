package app

import "testing"

func TestGitRevisionPickerSelection(t *testing.T) {
	picker := gitRevisionPicker{choices: []revisionChoice{
		{ref: "refs/heads/main", label: "main", detail: "Merge feature"},
		{ref: "refs/heads/feature", label: "feature"},
	}}
	picker.filterChoices()
	if got := picker.revision(); got != "refs/heads/main" {
		t.Fatalf("initial revision = %q, want main", got)
	}
	picker.query = "feature"
	picker.filterChoices()
	if got := picker.revision(); got != "refs/heads/feature" {
		t.Fatalf("revision for exact name = %q, want feature", got)
	}
	picker.list.Choose(0)
	if got := picker.revision(); got != "refs/heads/main" {
		t.Fatalf("revision after choosing a search result = %q, want main", got)
	}
	picker.query = " HEAD~2 "
	picker.filterChoices()
	if got := picker.revision(); got != "HEAD~2" {
		t.Fatalf("manual revision = %q, want HEAD~2", got)
	}
	picker.branchesOnly = true
	if got := picker.revision(); got != "" {
		t.Fatalf("branch picker accepted unmatched revision %q", got)
	}
}
