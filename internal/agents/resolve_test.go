package agents

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/Licoy/huncrow/internal/lspinstall"
	"github.com/Licoy/huncrow/internal/settings"
)

func TestPresets(t *testing.T) {
	wantIDs := []string{"claude-code", "codex", "antigravity", "opencode", "gemini", "qwen-code", "copilot", "kimi"}
	wantArgs := [][]string{nil, nil, {"acp"}, {"acp"}, {"--acp"}, {"--acp"}, {"--acp"}, {"acp"}}
	presets := Presets()
	if len(presets) != len(wantIDs) {
		t.Fatalf("got %d presets, want %d", len(presets), len(wantIDs))
	}
	for i, p := range presets {
		if p.ID != wantIDs[i] || !slices.Equal(p.Args, wantArgs[i]) {
			t.Errorf("preset %d = %#v, want ID %q and args %q", i, p, wantIDs[i], wantArgs[i])
		}
		if p.Name == "" || p.CLI == "" || p.Homepage == "" || !slices.Contains(p.LoginHint, p.CLI) {
			t.Errorf("missing metadata for %q: %#v", p.ID, p)
		}
	}
	presets[2].Args[0] = "changed"
	presets[2].LoginHint[0] = "changed"
	if got := Presets()[2]; got.Args[0] != "acp" || got.LoginHint[0] != "agy" {
		t.Fatalf("preset metadata is shared: %#v", got)
	}
}

func TestResolveNativeAndCustom(t *testing.T) {
	bin := t.TempDir()
	native := stubExecutable(t, bin, "agy")
	override := stubExecutable(t, bin, "other-acp")
	custom := stubExecutable(t, bin, "my-acp")
	set := settings.Settings{AIAgents: map[string]settings.AIAgent{
		"claude-code": {Name: "My Claude", Command: []string{"other-acp", "--custom"}},
		"codex":       {Command: []string{"missing"}},
		"opencode":    {Disabled: true, Command: []string{"missing"}},
		"a-broken":    {Command: []string{"missing"}},
		"b-empty":     {},
		"c-disabled":  {Disabled: true},
		"z-custom":    {Name: "My Agent", Command: []string{"my-acp", "acp"}},
	}}
	agents := Resolve(t.Context(), set, []string{"PATH=" + bin}, nil)
	assertAgent(t, agents, "claude-code", Ready, override, []string{"--custom"})
	assertAgent(t, agents, "codex", Invalid, "", nil)
	assertAgent(t, agents, "antigravity", Ready, native, []string{"acp"})
	assertAgent(t, agents, "opencode", Disabled, "", nil)
	assertAgent(t, agents, "gemini", MissingCLI, "", nil)
	assertAgent(t, agents, "a-broken", Invalid, "", nil)
	assertAgent(t, agents, "b-empty", Invalid, "", nil)
	assertAgent(t, agents, "c-disabled", Disabled, "", nil)
	assertAgent(t, agents, "z-custom", Ready, custom, []string{"acp"})
	if a, b := agents[0], agents[len(agents)-1]; a.Name != "My Claude" || a.Preset == nil || a.Preset.ID != "claude-code" || b.Name != "My Agent" || b.Preset != nil {
		t.Fatalf("incorrect preset or name override: %#v, %#v", a, b)
	}
	wantOrder := []string{"claude-code", "codex", "antigravity", "opencode", "gemini", "qwen-code", "copilot", "kimi", "a-broken", "b-empty", "c-disabled", "z-custom"}
	var gotOrder []string
	for _, a := range agents {
		gotOrder = append(gotOrder, a.ID)
	}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("agent IDs = %v, want %v", gotOrder, wantOrder)
	}
}

func TestResolveAdapters(t *testing.T) {
	bin := t.TempDir()
	stubExecutable(t, bin, "claude")
	stubExecutable(t, bin, "codex")
	env := []string{"PATH=" + bin}
	archive := filepath.Join(bin, "managed-claude")
	node := filepath.Join(bin, "managed-node")
	script := filepath.Join(bin, "node_modules", "codex-acp", "entry.js")
	tests := []struct {
		name, id, adapter string
		env               []string
		inst              *testInstaller
		want              Status
	}{
		{"CLI required", "codex", "codex-acp", nil, &testInstaller{command: []string{node, script}}, MissingCLI},
		{"no installer", "codex", "codex-acp", env, nil, MissingAdapter},
		{"installable", "codex", "codex-acp", env, &testInstaller{}, MissingAdapter},
		{"unsupported", "codex", "codex-acp", env, &testInstaller{reason: lspinstall.ReasonUnsupportedPlatform}, MissingAdapter},
		{"node required", "codex", "codex-acp", env, &testInstaller{reason: lspinstall.ReasonNeedsNode}, NeedsNode},
		{"managed archive", "claude-code", "claude-agent-acp", env, &testInstaller{command: []string{archive}}, Ready},
		{"managed npm", "codex", "codex-acp", env, &testInstaller{command: []string{node, script}, reason: lspinstall.ReasonNeedsNode}, Ready},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var inst Installer
			if tt.inst != nil {
				tt.inst.adapter = tt.adapter
				inst = tt.inst
			}
			var command []string
			if tt.want == Ready {
				command = tt.inst.command
			}
			agents := Resolve(t.Context(), settings.Settings{}, tt.env, inst)
			if len(command) == 0 {
				assertAgent(t, agents, tt.id, tt.want, "", nil)
			} else {
				resolved := assertAgent(t, agents, tt.id, tt.want, command[0], command[1:])
				if len(command) > 1 {
					want := command[1]
					resolved.Launch.Args[0] = "changed"
					if command[1] != want {
						t.Fatal("launch arguments share the installed command")
					}
				}
			}
			if tt.inst != nil && (tt.inst.checkedInstallation != (tt.want != MissingCLI) ||
				tt.inst.checkedAvailability != (tt.want == MissingAdapter || tt.want == NeedsNode)) {
				t.Fatalf("installer queries = Installed:%t, Available:%t", tt.inst.checkedInstallation, tt.inst.checkedAvailability)
			}
		})
	}
}

func TestResolveLaunchEnvironment(t *testing.T) {
	baseDir, overlayDir := t.TempDir(), t.TempDir()
	stubExecutable(t, baseDir, "agy")
	overridden := stubExecutable(t, overlayDir, "agy")
	pathKey := "PATH"
	if runtime.GOOS == "windows" {
		pathKey = "Path"
	}
	env := []string{"PATH=" + baseDir, "VAR=original", "KEPT=value"}
	overrideEnv := map[string]string{pathKey: overlayDir, "VAR": "overridden=value", "EMPTY": ""}
	args := []string{"agy", "custom"}
	set := settings.Settings{AIAgents: map[string]settings.AIAgent{
		"antigravity": {Env: overrideEnv},
		"custom":      {Command: args},
	}}
	got := Resolve(t.Context(), set, env, nil)
	native := assertAgent(t, got, "antigravity", Ready, overridden, []string{"acp"})
	custom := assertAgent(t, got, "custom", Ready, filepath.Join(baseDir, executableName("agy")), []string{"custom"})
	wantEnv := append(slices.Clone(env), "EMPTY=", pathKey+"="+overlayDir, "VAR=overridden=value")
	if !slices.Equal(native.Launch.Env, wantEnv) || !slices.Equal(custom.Launch.Env, env) {
		t.Fatalf("launch environments = %q, %q", native.Launch.Env, custom.Launch.Env)
	}
	native.Launch.Env[0] = "PATH=changed"
	native.Launch.Args[0] = "changed"
	custom.Launch.Args[0] = "changed"
	if !slices.Equal(custom.Launch.Env, env) || env[0] != "PATH="+baseDir ||
		native.Preset.Args[0] != "acp" || args[1] != "custom" || overrideEnv[pathKey] != overlayDir {
		t.Fatal("resolved launch data shares mutable input or other result")
	}
}

func TestResolveWithoutGlobalPath(t *testing.T) {
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Chdir(bin)
	path := stubExecutable(t, bin, "my-acp")
	set := settings.Settings{AIAgents: map[string]settings.AIAgent{
		"relative": {Command: []string{"." + string(os.PathSeparator) + "my-acp"}},
		"from-env": {Command: []string{"my-acp"}},
	}}
	agents := Resolve(t.Context(), set, nil, nil)
	assertAgent(t, agents, "from-env", Invalid, "", nil)
	relative := assertAgent(t, agents, "relative", Ready, path, nil)
	if relative.Launch.Env == nil || len(relative.Launch.Env) != 0 {
		t.Fatalf("expected an explicit empty environment, got %#v", relative.Launch.Env)
	}
}

func TestResolveWithDetectorCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	calls := 0
	dir := t.TempDir()
	detector := pathLookup(func(_ []string, name string) (string, error) {
		calls++
		cancel()
		return filepath.Join(dir, name), nil
	})
	if got := ResolveWithDetector(ctx, settings.Settings{}, nil, nil, detector); got != nil || calls != 1 {
		t.Fatalf("canceled detection returned %v after %d lookups", got, calls)
	}
}

func TestDefaultAgent(t *testing.T) {
	agents := []Agent{{ID: "claude-code", Status: MissingAdapter}, {ID: "gemini", Status: Ready}, {ID: "kimi", Status: Ready}}
	for _, tt := range []struct{ configured, want string }{
		{"", "gemini"}, {"unlisted", "gemini"}, {"claude-code", "gemini"}, {"kimi", "kimi"},
	} {
		if got, ok := DefaultAgent(agents, tt.configured); got != tt.want || !ok {
			t.Errorf("DefaultAgent(%q) = %q, %t, want %q, true", tt.configured, got, ok, tt.want)
		}
	}
	if got, ok := DefaultAgent(agents[:1], "claude-code"); got != "" || ok {
		t.Fatalf("no ready agent: got %q, %t", got, ok)
	}
}

var _ Installer = (*lspinstall.Installer)(nil)

type testInstaller struct {
	adapter             string
	command             []string
	reason              lspinstall.Reason
	checkedInstallation bool
	checkedAvailability bool
}

func (in *testInstaller) Available(name string) lspinstall.Availability {
	if name != in.adapter {
		return lspinstall.Availability{}
	}
	in.checkedAvailability = true
	return lspinstall.Availability{Reason: in.reason}
}

func (in *testInstaller) Installed(name string) (lspinstall.Installed, bool) {
	if name != in.adapter {
		return lspinstall.Installed{}, false
	}
	in.checkedInstallation = true
	return lspinstall.Installed{Command: in.command}, in.command != nil
}

func stubExecutable(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, executableName(name))
	if err := os.WriteFile(path, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func executableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func assertAgent(t *testing.T, agents []Agent, id string, status Status, command string, args []string) Agent {
	t.Helper()
	for _, a := range agents {
		if a.ID == id {
			if a.Status != status || a.Launch.Command != command || !slices.Equal(a.Launch.Args, args) {
				t.Fatalf("%s: got status %v and command %q %q (%s), want %v and %q %q",
					id, a.Status, a.Launch.Command, a.Launch.Args, a.Detail, status, command, args)
			}
			return a
		}
	}
	t.Fatalf("missing agent %q", id)
	return Agent{}
}
