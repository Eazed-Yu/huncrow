package lsp

import "testing"

func TestRuntimeMisuse(t *testing.T) {
	for _, tt := range []struct {
		name    string
		command []string
		want    string
	}{
		{"java", []string{"/usr/bin/java"}, "Java"},
		{"javac", []string{`C:\Program Files\Java\bin\JAVAC.EXE`}, "Java"},
		{"python", []string{"python"}, "Python"},
		{"python3", []string{"python3"}, "Python"},
		{"py", []string{`C:PY.CmD`}, "Python"},
		{"node", []string{`\\server\bin\NODE.BAT`}, "Node.js"},
		{"nodejs", []string{"nodejs"}, "Node.js"},
		{"ruby", []string{"ruby"}, "Ruby"},
		{"go", []string{"go"}, "Go"},
		{"php", []string{"php"}, "PHP"},
		{"perl", []string{"perl"}, "Perl"},
		{"dotnet", []string{"dotnet"}, ".NET"},
		{"gcc", []string{"gcc"}, "GCC"},
		{"g++", []string{"g++"}, "G++"},
		{"clang", []string{"clang"}, "Clang"},
		{"clang++", []string{"clang++"}, "Clang"},
		{"rustc", []string{"rustc"}, "Rust"},
		{"cargo", []string{"cargo"}, "Rust"},
		{"swift", []string{"swift"}, "Swift"},
		{"kotlin", []string{"kotlin"}, "Kotlin"},
		{"kotlinc", []string{"kotlinc"}, "Kotlin"},
		{"scala", []string{"scala"}, "Scala"},
		{"lua", []string{"lua"}, "Lua"},
		{"luajit", []string{"luajit"}, "LuaJIT"},
		{"elixir", []string{"elixir"}, "Elixir"},
		{"erl", []string{"erl"}, "Erlang"},
		{"ghc", []string{"ghc"}, "Haskell"},
		{"dart", []string{"dart"}, "Dart"},
		{"deno", []string{"deno"}, "Deno"},
		{"bun", []string{"bun"}, "Bun"},
		{"no command", nil, ""},
		{"empty command", []string{""}, ""},
		{"runtime with args", []string{"java.exe", "-jar", "jdtls.jar"}, ""},
		{"dart language server", []string{"dart", "language-server"}, ""},
		{"server with similar name", []string{`C:\Python\python-lsp.exe`}, ""},
		{"other suffix", []string{"java.sh"}, ""},
		{"version suffix", []string{"python3.14"}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if runtime, ok := RuntimeMisuse(tt.command); runtime != tt.want || ok != (tt.want != "") {
				t.Errorf("RuntimeMisuse(%q) = %q, %v; want %q, %v", tt.command, runtime, ok, tt.want, tt.want != "")
			}
		})
	}
}
