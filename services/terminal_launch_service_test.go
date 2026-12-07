package services

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestTerminalOptionsForPlatform(t *testing.T) {
	cases := []struct {
		goos string
		want []string
	}{
		{"darwin", []string{terminalIDTerminal, terminalIDITerm2, terminalIDGhostty}},
		{"windows", []string{terminalIDWT, terminalIDCmd, terminalIDPowerShell, terminalIDGitBash}},
		{"linux", []string{}},
	}
	for _, tc := range cases {
		got := terminalOptionsForPlatform(tc.goos)
		if strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("terminalOptionsForPlatform(%q) = %v, want %v", tc.goos, got, tc.want)
		}
	}
}

func TestResolveTerminalID(t *testing.T) {
	// 空值使用平台默认
	if got, err := resolveTerminalID("", "darwin"); err != nil || got != terminalIDTerminal {
		t.Fatalf("darwin default = %q, %v; want %q", got, err, terminalIDTerminal)
	}
	if got, err := resolveTerminalID("  ", "windows"); err != nil || got != terminalIDWT {
		t.Fatalf("windows default = %q, %v; want %q", got, err, terminalIDWT)
	}
	// 当前平台列表内的值原样返回（去除首尾空白）
	if got, err := resolveTerminalID(" iterm2 ", "darwin"); err != nil || got != terminalIDITerm2 {
		t.Fatalf("iterm2 = %q, %v", got, err)
	}
	// 其他平台的终端不可选
	if _, err := resolveTerminalID(terminalIDWT, "darwin"); err == nil {
		t.Fatal("expected error for windows terminal on darwin")
	}
	if _, err := resolveTerminalID(terminalIDTerminal, "windows"); err == nil {
		t.Fatal("expected error for macOS terminal on windows")
	}
	// Linux 不支持打开终端
	if _, err := resolveTerminalID("", "linux"); err == nil {
		t.Fatal("expected error on linux")
	}
}

func TestPinnedClaudeBaseURL(t *testing.T) {
	cases := []struct {
		addr string
		want string
	}{
		{":18100", "http://127.0.0.1:18100/pin/claude/42"},
		{"127.0.0.1:18100", "http://127.0.0.1:18100/pin/claude/42"},
		{"http://127.0.0.1:19000", "http://127.0.0.1:19000/pin/claude/42"},
	}
	for _, tc := range cases {
		if got := pinnedClaudeBaseURL(tc.addr, 42); got != tc.want {
			t.Fatalf("pinnedClaudeBaseURL(%q) = %q, want %q", tc.addr, got, tc.want)
		}
	}
}

func TestBuildClaudePinSettingsJSON(t *testing.T) {
	baseURL := `http://127.0.0.1:18100/pin/claude/7`
	raw := buildClaudePinSettingsJSON(baseURL)

	var parsed struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("pin settings is not valid JSON: %v\n%s", err, raw)
	}
	if parsed.Env["ANTHROPIC_BASE_URL"] != baseURL {
		t.Fatalf("ANTHROPIC_BASE_URL = %q, want %q", parsed.Env["ANTHROPIC_BASE_URL"], baseURL)
	}
	if parsed.Env["ANTHROPIC_AUTH_TOKEN"] != pinnedClaudeAuthPlaceholder {
		t.Fatalf("ANTHROPIC_AUTH_TOKEN = %q, want placeholder", parsed.Env["ANTHROPIC_AUTH_TOKEN"])
	}
	if strings.Contains(raw, "sk-") || strings.Contains(raw, "ANTHROPIC_API_KEY") {
		t.Fatalf("pin settings must not contain a real API key: %s", raw)
	}
}

func TestBuildClaudePinSettingsJSONEscapesQuotes(t *testing.T) {
	raw := buildClaudePinSettingsJSON(`http://x/"y\z`)
	var parsed struct {
		Env map[string]string `json:"env"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("invalid JSON after escaping: %v\n%s", err, raw)
	}
	if parsed.Env["ANTHROPIC_BASE_URL"] != `http://x/"y\z` {
		t.Fatalf("escaped value round-trip failed: %q", parsed.Env["ANTHROPIC_BASE_URL"])
	}
}

func TestBuildPOSIXLaunchScript(t *testing.T) {
	script := buildPOSIXLaunchScript("/Users/me/it's here", "/Users/me/.code-switch/terminal/claude-pin-1.json")

	if !strings.HasPrefix(script, "#!/bin/bash\n") {
		t.Fatalf("missing shebang: %s", script)
	}
	// 目录中的单引号必须被转义
	if !strings.Contains(script, `cd -- '/Users/me/it'\''s here' || exit 1`) {
		t.Fatalf("directory not quoted safely: %s", script)
	}
	if !strings.Contains(script, `-ilc`) || !strings.Contains(script, "claude --settings") {
		t.Fatalf("launch command missing: %s", script)
	}
	if !strings.Contains(script, "/Users/me/.code-switch/terminal/claude-pin-1.json") {
		t.Fatalf("pin settings path missing: %s", script)
	}
}

func TestBuildWindowsLaunchScript(t *testing.T) {
	script := buildWindowsLaunchScript(`C:\work\demo`, `C:\Users\me\.code-switch\terminal\claude-pin-1.json`)
	if !strings.Contains(script, `cd /d "C:\work\demo"`) {
		t.Fatalf("cd missing: %s", script)
	}
	if !strings.Contains(script, `claude --settings "C:\Users\me\.code-switch\terminal\claude-pin-1.json"`) {
		t.Fatalf("claude command missing: %s", script)
	}
}

func TestBuildTerminalCommand(t *testing.T) {
	const (
		dir        = "/Users/me/work"
		scriptPath = "/Users/me/.code-switch/terminal/launch-claude-1.sh"
		pinPath    = "/Users/me/.code-switch/terminal/claude-pin-1.json"
	)

	name, args, err := buildTerminalCommand(terminalIDTerminal, "darwin", dir, scriptPath, pinPath)
	if err != nil || name != "open" || !containsArg(args, "Terminal") || !containsArg(args, scriptPath) {
		t.Fatalf("Terminal.app: name=%q args=%v err=%v", name, args, err)
	}

	name, args, err = buildTerminalCommand(terminalIDITerm2, "darwin", dir, scriptPath, pinPath)
	if err != nil || name != "osascript" || !containsArgSubstring(args, "create window with default profile command") {
		t.Fatalf("iTerm2: name=%q args=%v err=%v", name, args, err)
	}

	name, args, err = buildTerminalCommand(terminalIDGhostty, "darwin", dir, scriptPath, pinPath)
	if err != nil || name != "open" || args[0] != "-na" || args[1] != "Ghostty" {
		t.Fatalf("Ghostty: name=%q args=%v err=%v", name, args, err)
	}
	if !containsArg(args, scriptPath) {
		t.Fatalf("Ghostty args must include script path: %v", args)
	}

	name, args, err = buildTerminalCommand(terminalIDWT, "windows", `C:\work`, `C:\s\launch.bat`, `C:\s\pin.json`)
	if err != nil || name != "cmd" || !containsArg(args, "wt") || !containsArg(args, `C:\work`) {
		t.Fatalf("Windows Terminal: name=%q args=%v err=%v", name, args, err)
	}

	name, args, err = buildTerminalCommand(terminalIDCmd, "windows", `C:\work`, `C:\s\launch.bat`, `C:\s\pin.json`)
	if err != nil || name != "cmd" || !containsArg(args, "/k") {
		t.Fatalf("CMD: name=%q args=%v err=%v", name, args, err)
	}

	name, args, err = buildTerminalCommand(terminalIDPowerShell, "windows", `C:\work`, `C:\s\launch.bat`, `C:\s\pin.json`)
	if err != nil || name != "cmd" || !containsArg(args, "powershell") {
		t.Fatalf("PowerShell: name=%q args=%v err=%v", name, args, err)
	}

	name, args, err = buildTerminalCommand(terminalIDGitBash, "windows", `C:\work`, `C:\s\launch.bat`, `C:\Users\me\pin.json`)
	if err != nil || name != "cmd" || !containsArgSubstring(args, "git-bash.exe") || !containsArg(args, "--cd=C:\\work") {
		t.Fatalf("Git Bash: name=%q args=%v err=%v", name, args, err)
	}
	if !containsArgSubstring(args, "/c/Users/me/pin.json") {
		t.Fatalf("Git Bash command must use POSIX pin path: %v", args)
	}

	// 终端与平台不匹配时报错
	if _, _, err := buildTerminalCommand(terminalIDWT, "darwin", dir, scriptPath, pinPath); err == nil {
		t.Fatal("expected error for mismatched terminal")
	}
}

func TestGitBashExecutableEnvOverride(t *testing.T) {
	t.Setenv("GIT_INSTALL_ROOT", "/opt/git")
	if got := gitBashExecutable(); got != filepath.Join("/opt/git", "git-bash.exe") {
		t.Fatalf("gitBashExecutable() = %q", got)
	}
}

func TestToPOSIXPath(t *testing.T) {
	cases := map[string]string{
		`C:\Users\me\pin.json`: "/c/Users/me/pin.json",
		`D:/data/x`:            "/d/data/x",
		`/already/posix`:       "/already/posix",
	}
	for input, want := range cases {
		if got := toPOSIXPath(input); got != want {
			t.Fatalf("toPOSIXPath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestQuoteHelpers(t *testing.T) {
	if got := shellQuote("a'b"); got != `'a'\''b'` {
		t.Fatalf("shellQuote = %q", got)
	}
	if got := psQuote("a'b"); got != `'a''b'` {
		t.Fatalf("psQuote = %q", got)
	}
	if got := appleScriptQuote(`say "hi" \o`); got != `"say \"hi\" \\o"` {
		t.Fatalf("appleScriptQuote = %q", got)
	}
	if got := jsonStringLiteral("a\"b\\c"); got != `"a\"b\\c"` {
		t.Fatalf("jsonStringLiteral = %q", got)
	}
}

func TestFilterPinnedProviderByRef(t *testing.T) {
	providers := []Provider{
		{ID: 1, Name: "alpha"},
		{ID: 2, Name: "beta"},
		{ID: 0, Name: "gamma"}, // 无数字 ID 时按名称标识
	}

	if got := filterPinnedProviderByRef(providers, "2"); len(got) != 1 || got[0].Name != "beta" {
		t.Fatalf("ref 2 => %+v", got)
	}
	if got := filterPinnedProviderByRef(providers, "gamma"); len(got) != 1 || got[0].Name != "gamma" {
		t.Fatalf("ref gamma => %+v", got)
	}
	if got := filterPinnedProviderByRef(providers, "99"); len(got) != 0 {
		t.Fatalf("missing ref must return empty, got %+v", got)
	}
}

func TestEnsureTerminalScriptDirPermissions(t *testing.T) {
	home := t.TempDir()
	service := &TerminalLaunchService{homeDirFunc: func() (string, error) { return home, nil }}

	dir, err := service.ensureTerminalScriptDir()
	if err != nil {
		t.Fatalf("ensureTerminalScriptDir: %v", err)
	}
	if want := filepath.Join(home, appSettingsDir, terminalScriptDirName); dir != want {
		t.Fatalf("dir = %q, want %q", dir, want)
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		t.Fatalf("script dir not created: %v", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("script dir must be private, mode=%v", info.Mode().Perm())
	}
}

func TestLaunchScriptFor(t *testing.T) {
	path, content := launchScriptFor("darwin", "/tmp/t", "/work", "/tmp/t/pin.json", 5)
	if !strings.HasPrefix(filepath.Base(path), "launch-claude-5-") || !strings.HasSuffix(path, ".command") || !strings.Contains(content, "#!/bin/bash") {
		t.Fatalf("darwin script: %s\n%s", path, content)
	}
	path, content = launchScriptFor("windows", `C:\t`, `C:\work`, `C:\t\pin.json`, 5)
	if !strings.HasPrefix(filepath.Base(path), "launch-claude-5-") || !strings.HasSuffix(path, ".bat") || !strings.Contains(content, "@echo off") {
		t.Fatalf("windows script: %s\n%s", path, content)
	}
}

func TestRunTerminalLauncherReportsFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("依赖 POSIX sh")
	}
	if err := runTerminalLauncher("sh", []string{"-c", "exit 0"}); err != nil {
		t.Fatalf("成功退出不应返回错误: %v", err)
	}
	err := runTerminalLauncher("sh", []string{"-c", "echo 'not authorized' >&2; exit 3"})
	if err == nil || !strings.Contains(err.Error(), "not authorized") {
		t.Fatalf("非零退出应返回 stderr 信息，got %v", err)
	}
}

func containsArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func containsArgSubstring(args []string, want string) bool {
	for _, arg := range args {
		if strings.Contains(arg, want) {
			return true
		}
	}
	return false
}
