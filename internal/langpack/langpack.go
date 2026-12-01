// Package langpack validates external translations against the source catalog.
package langpack

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo/i18n"
	"testing/fstest"
)

// MaxFileSize is the largest accepted external catalog, in bytes.
const MaxFileSize = 1 << 20

// Kind identifies a validation problem.
type Kind int

const (
	ReadFailed     Kind = iota + 1 // Unable to scan the directory or read a file.
	TooLarge                       // A file exceeds MaxFileSize.
	InvalidJSON                    // A file is not an ARB object or a value has the wrong type.
	InvalidTag                     // A filename does not contain a valid language tag.
	BuiltinTag                     // A filename's tag matches a built-in tag.
	DuplicateTag                   // Multiple files match the same tag ignoring case.
	TagMismatch                    // The @@locale value does not match the filename's tag.
	UnknownKey                     // A message key is absent from the source catalog.
	InvalidMessage                 // A message is invalid ICU MessageFormat.
	ArgMismatch                    // An argument is absent from the source message or has an incompatible kind.
)

// Problem describes why an external catalog was rejected. File is its base
// name, or "." for a directory scan error. Key is empty for file-level
// problems. Detail contains the related error, tag or argument when available.
// A Problem can be read concurrently while it is read-only.
type Problem struct {
	File   string
	Key    string
	Kind   Kind
	Detail string
}

// Pack is a validated external catalog with its original tag, base filename
// and bytes. Missing counts untranslated source messages. A Pack can be read
// concurrently if it and its Data are read-only after creation.
type Pack struct {
	Tag     string
	File    string
	Missing int
	Data    []byte
}

// Result contains accepted catalogs sorted by tag and problems sorted by
// filename, message key and kind.
// A Result supports concurrent reads if Packs, their Data and Problems are
// read-only after creation.
type Result struct {
	Packs    []Pack
	Problems []Problem
}

// FS returns the accepted catalogs as <Tag>.json files with their original
// bytes. MyGo only registers files whose tags are in its canonical form and
// are not pseudo locales.
func (r Result) FS() fs.FS {
	files := make(fstest.MapFS, len(r.Packs))
	for _, pack := range r.Packs {
		files[pack.Tag+".json"] = &fstest.MapFile{Data: slices.Clone(pack.Data)}
	}
	return files
}

// Tags returns the accepted tags in lexicographic order.
func (r Result) Tags() []string {
	var tags []string
	for _, pack := range r.Packs {
		tags = append(tags, pack.Tag)
	}
	slices.Sort(tags)
	return tags
}

// Load validates the top-level .json files of dir against source + ".json"
// in src. An empty or missing dir yields an empty result. Source catalog
// errors are fatal. External catalog problems are returned in the Result.
func Load(dir string, src fs.FS, source string, builtin []string) (Result, error) {
	if dir == "" {
		return Result{}, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		// Windows reports a file in place of the folder as missing too.
		if _, statErr := os.Stat(dir); errors.Is(statErr, fs.ErrNotExist) {
			return Result{}, nil
		}
	}
	var result Result
	if err != nil {
		result.Problems = append(result.Problems, Problem{File: ".", Kind: ReadFailed, Detail: err.Error()})
	}
	sourceCatalog, err := readSource(src, source+".json")
	if err != nil {
		return Result{}, err
	}
	files, problems := filterCandidates(scanCandidates(dir, entries), builtin)
	result.Problems = append(result.Problems, problems...)
	for _, file := range files {
		pack, problems := loadPack(dir, file, sourceCatalog)
		if len(problems) != 0 {
			result.Problems = append(result.Problems, problems...)
			continue
		}
		result.Packs = append(result.Packs, pack)
	}
	slices.SortFunc(result.Packs, func(a, b Pack) int { return cmp.Compare(a.Tag, b.Tag) })
	slices.SortStableFunc(result.Problems, compareProblems)
	return result, nil
}

func compareProblems(a, b Problem) int {
	if order := cmp.Compare(a.File, b.File); order != 0 {
		return order
	}
	if order := cmp.Compare(a.Key, b.Key); order != 0 {
		return order
	}
	return cmp.Compare(a.Kind, b.Kind)
}

type candidate struct {
	file string
	tag  string
}

func scanCandidates(dir string, entries []fs.DirEntry) []candidate {
	var files []candidate
	for _, entry := range entries {
		name := entry.Name()
		tag, jsonFile := strings.CutSuffix(name, ".json")
		if !jsonFile || entry.IsDir() {
			continue
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			info, err := os.Stat(filepath.Join(dir, name))
			if err == nil && info.IsDir() {
				continue
			}
			// An unresolved symlink is handled as a read failure when loaded.
		}
		files = append(files, candidate{file: name, tag: tag})
	}
	return files
}

func filterCandidates(files []candidate, builtin []string) ([]candidate, []Problem) {
	reserved := make(map[string]bool, len(builtin))
	for _, tag := range builtin {
		reserved[strings.ToLower(tag)] = true
	}
	counts := make(map[string]int, len(files))
	var valid []candidate
	var problems []Problem
	for _, file := range files {
		if !validTag(file.tag) {
			problems = append(problems, Problem{File: file.file, Kind: InvalidTag, Detail: file.tag})
			continue
		}
		counts[strings.ToLower(file.tag)]++
		valid = append(valid, file)
	}
	var accepted []candidate
	for _, file := range valid {
		key := strings.ToLower(file.tag)
		var kind Kind
		switch {
		case reserved[key]:
			kind = BuiltinTag
		case counts[key] > 1:
			kind = DuplicateTag
		case i18n.IsPseudo(file.tag):
			kind = InvalidTag
		case i18n.Normalize(file.tag) != file.tag:
			// i18n.Catalog.Add takes only canonical names, as pt-BR.json,
			// and rejects the whole batch for one that is not.
			problems = append(problems, Problem{File: file.file, Kind: InvalidTag,
				Detail: fmt.Sprintf("%s: rename to %s.json", file.tag, i18n.Normalize(file.tag))})
			continue
		default:
			accepted = append(accepted, file)
			continue
		}
		problems = append(problems, Problem{File: file.file, Kind: kind, Detail: file.tag})
	}
	return accepted, problems
}

func loadPack(dir string, file candidate, source sourceMessages) (Pack, []Problem) {
	data, err := readPackFile(filepath.Join(dir, file.file))
	if err != nil {
		kind := ReadFailed
		if errors.Is(err, errTooLarge) {
			kind = TooLarge
		}
		return Pack{}, []Problem{{File: file.file, Kind: kind, Detail: err.Error()}}
	}
	return validatePack(file, data, source)
}

var errTooLarge = fmt.Errorf("file exceeds %d bytes", MaxFileSize)

func readPackFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular file, got %s", info.Mode().Type())
	}
	if info.Size() > MaxFileSize {
		return nil, errTooLarge
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileSize {
		return nil, errTooLarge
	}
	return data, nil
}

// EnsureDir creates dir, the folder users put packs in, with its parents
// when it is missing, so it can be shown to them.
func EnsureDir(dir string) error {
	if dir == "" {
		return errors.New("langpack: no folder")
	}
	return os.MkdirAll(dir, 0o755)
}
