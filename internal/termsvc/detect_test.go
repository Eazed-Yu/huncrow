package termsvc

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestDetectUnixPriorityAndAliases(t *testing.T) {
	p := detectFixture{
		shellsFile: "# installed shells\r\n\n/bin/sh\n/bin/bash\n/bin/bash\n/usr/bin/fish\n/unresolved/fish\n" +
			"/usr/local/bin/zsh\n/bin/zsh # system copy\n/missing/zsh\n/bin/dash\nrelative/zsh\n",
		files: []string{
			"/opt/bin/bash", "/bin/bash", "/bin/zsh", "/usr/local/bin/zsh",
			"/usr/bin/fish", "/unresolved/fish", "/bin/sh", "/bin/dash", "relative/zsh",
		},
		realPaths: map[string]string{
			"/opt/bin/bash":      "/bin/bash",
			"/usr/local/bin/zsh": "/bin/zsh",
			"/bin/sh":            "/bin/dash",
			"/unresolved/fish":   "",
		},
	}.probe()
	want := []Shell{
		{ID: "bash", Name: "bash", Path: "/opt/bin/bash", Args: []string{"-l"}},
		{ID: "zsh", Name: "zsh", Path: "/usr/local/bin/zsh", Args: []string{"-l"}},
		{ID: "fish", Name: "fish", Path: "/usr/bin/fish"},
		{ID: "sh", Name: "sh", Path: "/bin/sh"},
	}
	got := p.detect("darwin", []string{"SHELL=/opt/bin/bash"})
	assertDetectedShells(t, got, want)
	got[0].Args[0] = "-c"
	if got[1].Args[0] != "-l" {
		t.Fatal("detected shells share argument storage")
	}
	got = p.detect("darwin", []string{"SHELL=/opt/bin/bash"})
	assertDetectedShells(t, got, want)
}

func TestDetectUnixCustomAndMissingShellsFile(t *testing.T) {
	p := detectFixture{files: []string{"/opt/bin/elvish", "relative/bash"}}.probe()
	assertDetectedShells(t, p.detect("linux", []string{"SHELL=/opt/bin/elvish"}), []Shell{
		{ID: "custom", Name: "elvish", Path: "/opt/bin/elvish"},
	})
	assertDetectedShells(t, p.detect("linux", []string{"SHELL=relative/bash"}), nil)
	assertDetectedShells(t, p.detect("linux", []string{"SHELL=/missing/bash"}), nil)
	assertDetectedShells(t, p.detect("linux", []string{"shell=/opt/bin/elvish"}), nil)
}

func TestDetectUnixExecutableFiles(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("Unix executable permission check")
	}
	dir := t.TempDir()
	bash := filepath.Join(dir, "bash")
	sh := filepath.Join(dir, "sh")
	if err := os.WriteFile(bash, nil, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sh, nil, 0600); err != nil {
		t.Fatal(err)
	}
	p := nativeProbe()
	p.readFile = func(string) ([]byte, error) { return []byte(sh + "\n" + bash), nil }
	assertDetectedShells(t, p.detect("linux", []string{"SHELL=" + sh}), []Shell{
		{ID: "bash", Name: "bash", Path: bash},
	})
}

func TestDetectWindowsOnlyCommandPrompt(t *testing.T) {
	const cmd = `C:\Windows\System32\cmd.exe`
	p := detectFixture{files: []string{cmd}}.probe()
	env := []string{"COMSPEC=cmd.exe", "ComSpec=" + cmd}
	assertDetectedShells(t, p.detect("windows", env), []Shell{
		{ID: "cmd", Name: "Command Prompt", Path: cmd},
	})
}

func TestDetectWindowsOrderAndPriority(t *testing.T) {
	const (
		pathPwsh   = `D:\Tools\pwsh.exe`
		powershell = `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`
		cmd        = `C:\Windows\System32\cmd.exe`
		programGit = `C:\Program Files\Git\bin\bash.exe`
		wsl        = `C:\Windows\System32\wsl.exe`
	)
	p := detectFixture{
		files: []string{
			cmd, programGit, wsl, `C:\Program Files\PowerShell\7\pwsh.exe`, `D:\Git\bin\bash.exe`,
		},
		onPath: map[string]string{
			"pwsh": pathPwsh, "powershell": powershell, "git": `D:\Git\cmd\git.exe`,
		},
	}.probe()
	env := []string{`PROGRAMFILES=C:/Program Files/`, `systemroot=C:\Windows`, "COMSPEC=" + cmd}
	assertDetectedShells(t, p.detect("windows", env), []Shell{
		{ID: "pwsh", Name: "PowerShell 7", Path: pathPwsh},
		{ID: "powershell", Name: "Windows PowerShell", Path: powershell},
		{ID: "cmd", Name: "Command Prompt", Path: cmd},
		{ID: "gitbash", Name: "Git Bash", Path: programGit, Args: []string{"--login", "-i"}},
		{ID: "wsl", Name: "WSL", Path: wsl},
	})
}

func TestDetectWindowsInstallLocations(t *testing.T) {
	const pwsh = `C:\Program Files\PowerShell\7\pwsh.exe`
	const gitBash = `D:\Portable Git\bin\bash.exe`
	for _, git := range []string{
		`D:\Portable Git\cmd\git.exe`,
		`D:/Portable Git/BIN/git.exe`,
		`D:\Portable Git\mingw64\bin\git.exe`,
	} {
		t.Run(git, func(t *testing.T) {
			p := detectFixture{
				files:  []string{pwsh, gitBash},
				onPath: map[string]string{"git": git},
			}.probe()
			assertDetectedShells(t, p.detect("windows", []string{`ProgramFiles=C:\Program Files`}), []Shell{
				{ID: "pwsh", Name: "PowerShell 7", Path: pwsh},
				{ID: "gitbash", Name: "Git Bash", Path: gitBash, Args: []string{"--login", "-i"}},
			})
		})
	}
}

func TestDetectWindowsSkipsRelativeLocations(t *testing.T) {
	p := detectFixture{
		files: []string{
			`cmd.exe`, `C:\PowerShell\7\pwsh.exe`, `C:\Git\bin\bash.exe`, `\Windows\System32\wsl.exe`,
		},
		onPath: map[string]string{"pwsh": `C:pwsh.exe`},
	}.probe()
	env := []string{`ComSpec=cmd.exe`, `ProgramFiles=C:`, `SystemRoot=\Windows`}
	assertDetectedShells(t, p.detect("windows", env), nil)
}

type detectFixture struct {
	shellsFile string
	files      []string
	realPaths  map[string]string
	onPath     map[string]string
}

func (f detectFixture) probe() probe {
	return probe{
		readFile: func(name string) ([]byte, error) {
			if name == "/etc/shells" && f.shellsFile != "" {
				return []byte(f.shellsFile), nil
			}
			return nil, os.ErrNotExist
		},
		isFile: func(name string) bool { return slices.Contains(f.files, name) },
		realPath: func(name string) (string, error) {
			if resolved, ok := f.realPaths[name]; ok {
				if resolved == "" {
					return "", os.ErrNotExist
				}
				return resolved, nil
			}
			return name, nil
		},
		lookPath: func(_ []string, name string) (string, error) {
			if resolved, ok := f.onPath[strings.ToLower(name)]; ok {
				return resolved, nil
			}
			return "", os.ErrNotExist
		},
	}
}

func assertDetectedShells(t *testing.T, got, want []Shell) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("detected shells = %#v, want %#v", got, want)
	}
}
