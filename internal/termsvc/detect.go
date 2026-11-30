package termsvc

import (
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Licoy/huncrow/internal/shellenv"
)

// Shell describes a terminal shell. The caller owns each value and must
// synchronize any changes to it, including changes to Args.
type Shell struct {
	ID   string
	Name string
	Path string
	Args []string
}

// Detect discovers installed shells using env and the local filesystem.
func Detect(env []string) []Shell {
	return nativeProbe().detect(runtime.GOOS, env)
}

type probe struct {
	readFile func(string) ([]byte, error)
	lookPath func([]string, string) (string, error)
	isFile   func(string) bool
	realPath func(string) (string, error)
}

func nativeProbe() probe {
	return probe{
		readFile: os.ReadFile,
		lookPath: func(env []string, name string) (string, error) {
			resolved, err := shellenv.LookPath(env, name)
			if err != nil {
				return "", err
			}
			return filepath.Abs(resolved)
		},
		realPath: filepath.EvalSymlinks,
		isFile: func(name string) bool {
			if runtime.GOOS == "windows" {
				info, err := os.Stat(name)
				return err == nil && info.Mode().IsRegular()
			}
			_, err := shellenv.LookPath(nil, name)
			return err == nil
		},
	}
}

func (p probe) detect(goos string, env []string) []Shell {
	if goos == "windows" {
		return p.detectWindows(env)
	}
	return p.detectUnix(goos, env)
}

func (p probe) detectUnix(goos string, env []string) []Shell {
	var found []Shell
	seen := make(map[string]bool)
	add := func(id, name string) {
		if !p.isFile(name) {
			return
		}
		resolved, err := p.realPath(name)
		if err != nil || seen[resolved] {
			return
		}
		seen[resolved] = true
		shell := Shell{ID: id, Name: path.Base(name), Path: name}
		if goos == "darwin" && (id == "zsh" || id == "bash") {
			shell.Args = []string{"-l"}
		}
		found = append(found, shell)
	}

	standard := []string{"zsh", "bash", "fish", "sh"}
	if preferred := envValue(goos, env, "SHELL"); path.IsAbs(preferred) {
		id := path.Base(preferred)
		if !slices.Contains(standard, id) {
			id = "custom"
		}
		add(id, preferred)
	}
	data, err := p.readFile("/etc/shells")
	if err != nil {
		return found
	}
	paths := unixShellPaths(data)
	for _, id := range standard {
		for _, name := range paths[id] {
			add(id, name)
		}
	}
	return found
}

func unixShellPaths(data []byte) map[string][]string {
	paths := make(map[string][]string)
	for line := range strings.SplitSeq(string(data), "\n") {
		name, _, _ := strings.Cut(line, "#")
		name = strings.TrimSpace(name)
		if path.IsAbs(name) {
			id := path.Base(name)
			paths[id] = append(paths[id], name)
		}
	}
	return paths
}

func (p probe) detectWindows(env []string) []Shell {
	var found []Shell
	add := func(shell Shell) {
		if shell.Path != "" {
			found = append(found, shell)
		}
	}
	programFiles := envValue("windows", env, "ProgramFiles")
	pwsh := p.windowsLookPath(env, "pwsh")
	if pwsh == "" {
		pwsh = p.windowsFile(windowsJoin(programFiles, `PowerShell\7\pwsh.exe`))
	}
	add(Shell{ID: "pwsh", Name: "PowerShell 7", Path: pwsh})
	add(Shell{ID: "powershell", Name: "Windows PowerShell", Path: p.windowsLookPath(env, "powershell")})
	add(Shell{ID: "cmd", Name: "Command Prompt", Path: p.windowsFile(envValue("windows", env, "ComSpec"))})

	gitBash := p.windowsFile(windowsJoin(programFiles, `Git\bin\bash.exe`))
	if gitBash == "" {
		git := p.windowsLookPath(env, "git")
		gitBash = p.windowsFile(gitBashFromGit(git))
	}
	add(Shell{ID: "gitbash", Name: "Git Bash", Path: gitBash, Args: []string{"--login", "-i"}})

	systemRoot := envValue("windows", env, "SystemRoot")
	add(Shell{ID: "wsl", Name: "WSL", Path: p.windowsFile(windowsJoin(systemRoot, `System32\wsl.exe`))})
	return found
}

func (p probe) windowsLookPath(env []string, name string) string {
	found, err := p.lookPath(env, name)
	if err == nil && windowsIsAbs(found) {
		return found
	}
	return ""
}

func (p probe) windowsFile(name string) string {
	if windowsIsAbs(name) && p.isFile(name) {
		return name
	}
	return ""
}

func windowsIsAbs(name string) bool {
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "//") {
		server, share, ok := strings.Cut(name[2:], "/")
		return ok && server != "" && share != "" && share[0] != '/'
	}
	return len(name) >= 3 && name[1:3] == ":/" &&
		strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz", rune(name[0]))
}

func windowsJoin(root, suffix string) string {
	if !windowsIsAbs(root) {
		return ""
	}
	return strings.TrimRight(strings.ReplaceAll(root, "/", `\`), `\`) + `\` + suffix
}

func gitBashFromGit(git string) string {
	git = strings.ReplaceAll(git, "/", `\`)
	separator := strings.LastIndex(git, `\`)
	if separator < 0 {
		return ""
	}
	dir := git[:separator]
	lowerDir := strings.ToLower(dir)
	for _, suffix := range []string{`mingw32\bin`, `mingw64\bin`, "cmd", "bin"} {
		if strings.HasSuffix(lowerDir, `\`+suffix) {
			return windowsJoin(dir[:len(dir)-len(suffix)], `bin\bash.exe`)
		}
	}
	return ""
}

func envValue(goos string, env []string, key string) string {
	for _, entry := range slices.Backward(env) {
		name, value, ok := strings.Cut(entry, "=")
		if ok && (name == key || goos == "windows" && strings.EqualFold(name, key)) {
			return value
		}
	}
	return ""
}
