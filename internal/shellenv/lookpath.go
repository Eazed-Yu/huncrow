package shellenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// LookPath finds an executable using the supplied environment's PATH and, on Windows, PATHEXT.
func LookPath(env []string, name string) (string, error) {
	if name == "" {
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	extensions := pathExtensions(env)
	if filepath.Base(name) != name || filepath.VolumeName(name) != "" {
		if path := executableIn(name, extensions); path != "" {
			return path, nil
		}
		return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
	}
	for _, dir := range filepath.SplitList(envValue(env, "PATH")) {
		if dir == "" && runtime.GOOS == "windows" {
			continue
		}
		if path := executableIn(filepath.Join(dir, name), extensions); path != "" {
			return filepath.Abs(path)
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

func envValue(env []string, key string) string {
	for _, entry := range slices.Backward(env) {
		name, value, ok := strings.Cut(entry, "=")
		if ok && (name == key || runtime.GOOS == "windows" && strings.EqualFold(name, key)) {
			return value
		}
	}
	return ""
}

func pathExtensions(env []string) []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	value := envValue(env, "PATHEXT")
	if value == "" {
		return []string{".com", ".exe", ".bat", ".cmd"}
	}
	var extensions []string
	for ext := range strings.SplitSeq(strings.ToLower(value), ";") {
		if ext != "" {
			extensions = append(extensions, "."+strings.TrimPrefix(ext, "."))
		}
	}
	return extensions
}

func executableIn(path string, extensions []string) string {
	if runtime.GOOS != "windows" || slices.Contains(extensions, strings.ToLower(filepath.Ext(path))) {
		if isExecutable(path) {
			return path
		}
	}
	for _, ext := range extensions {
		if candidate := path + ext; isExecutable(candidate) {
			return candidate
		}
	}
	return ""
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	// A slash makes exec.LookPath check the candidate directly without reading PATH.
	if !strings.ContainsRune(path, '/') {
		path = "./" + path
	}
	_, err = exec.LookPath(path)
	return err == nil
}
