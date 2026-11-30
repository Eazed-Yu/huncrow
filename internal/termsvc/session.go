package termsvc

import (
	"path"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Default selects a detected shell or interprets the setting as a custom command.
// Custom commands support double quotes for grouping. Backslashes are literal.
// An unmatched double quote leaves the original setting as the executable path.
func Default(setting string, env []string) Shell {
	return nativeProbe().defaultShell(runtime.GOOS, setting, env)
}

func (p probe) defaultShell(goos, setting string, env []string) Shell {
	equal := func(a, b string) bool { return a == b }
	if goos == "windows" {
		equal = strings.EqualFold
	}
	shells := p.detect(goos, env)
	for _, shell := range shells {
		if equal(setting, shell.ID) || equal(setting, shell.Path) {
			return shell
		}
	}
	words, complete := commandWords(setting)
	if !complete {
		return customShell(setting, nil)
	}
	if len(words) == 0 {
		if len(shells) != 0 {
			return shells[0]
		}
		if goos == "windows" {
			return Shell{ID: "cmd", Name: "Command Prompt", Path: "cmd.exe"}
		}
		return Shell{ID: "sh", Name: "sh", Path: "/bin/sh"}
	}
	return customShell(p.customExecutable(goos, env, words[0]), words[1:])
}

func (p probe) customExecutable(goos string, env []string, executable string) string {
	isAbs := path.IsAbs
	if goos == "windows" {
		isAbs = windowsIsAbs
	}
	if executable == "" || isAbs(executable) {
		return executable
	}
	if resolved, err := p.lookPath(env, executable); err == nil && isAbs(resolved) {
		return resolved
	}
	return executable
}

func customShell(executable string, args []string) Shell {
	shell := Shell{ID: "custom", Path: executable, Args: args}
	shell.Name = Title(shell)
	return shell
}

func commandWords(command string) ([]string, bool) {
	var words []string
	var word strings.Builder
	var quoted, started bool
	for len(command) > 0 {
		char, width := utf8.DecodeRuneInString(command)
		switch {
		case char == '"':
			quoted = !quoted
			started = true
		case !quoted && unicode.IsSpace(char):
			if started {
				words = append(words, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteString(command[:width])
			started = true
		}
		command = command[width:]
	}
	if quoted {
		return nil, false
	}
	if started {
		words = append(words, word.String())
	}
	return words, true
}

// SessionEnv returns a new environment for a terminal session.
func SessionEnv(base []string, cwd, version string) []string {
	return sessionEnv(runtime.GOOS, base, cwd, version)
}

func sessionEnv(goos string, base []string, cwd, version string) []string {
	windows := goos == "windows"
	overrides := []string{
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"TERM_PROGRAM=huncrow",
		"TERM_PROGRAM_VERSION=" + version,
		"PWD=" + cwd,
	}
	if !windows && defaultLocale(envValue(goos, base, "LANG")) && defaultLocale(envValue(goos, base, "LC_ALL")) {
		overrides = append(overrides, "LANG=en_US.UTF-8")
	}
	return mergeSessionEnv(base, overrides, windows)
}

func mergeSessionEnv(base, overrides []string, windows bool) []string {
	env := make([]string, 0, len(base)+len(overrides))
	positions := make(map[string]int, len(base)+len(overrides))
	env = append(env, overrides...)
	for position, entry := range overrides {
		positions[sessionEnvKey(entry, windows)] = position
	}
	for _, entry := range base {
		key := sessionEnvKey(entry, windows)
		if key == "TERM_SESSION_ID" || key == "ITERM_SESSION_ID" || key == "ELECTRON_RUN_AS_NODE" || strings.HasPrefix(key, "VSCODE_") {
			continue
		}
		if position, found := positions[key]; found {
			if position >= len(overrides) {
				env[position] = entry
			}
			continue
		}
		if windows && key != "" {
			positions[key] = len(env)
		}
		env = append(env, entry)
	}
	return env
}

func defaultLocale(value string) bool {
	return value == "" || value == "C" || value == "POSIX"
}

func sessionEnvKey(entry string, windows bool) string {
	start := 0
	if windows && strings.HasPrefix(entry, "=") {
		// Windows drive working-directory entries have names like "=C:".
		start = 1
	}
	end := strings.IndexByte(entry[start:], '=')
	if end <= 0 {
		return ""
	}
	key := entry[:start+end]
	if windows {
		return strings.ToUpper(key)
	}
	return key
}

// Title returns the detected shell name or the custom executable's base name.
func Title(shell Shell) string {
	if shell.ID != "custom" {
		return shell.Name
	}
	name := shell.Path[strings.LastIndexAny(shell.Path, `/\`)+1:]
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		return name[:dot]
	}
	return name
}
