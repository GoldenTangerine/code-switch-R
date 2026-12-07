/**
 * @name: 终端启动服务
 * @Descripttion: 以固定供应商启动 Claude Code 终端。CLI 经本地代理访问指定供应商，真实 API Key 不写入终端或启动脚本。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-07 15:00:00
 * @LastEditTime: 2026-12-07 15:00:00
 * @FilePath: services/terminal_launch_service.go
 */
package services

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	terminalIDTerminal   = "terminal"
	terminalIDITerm2     = "iterm2"
	terminalIDGhostty    = "ghostty"
	terminalIDWT         = "wt"
	terminalIDCmd        = "cmd"
	terminalIDPowerShell = "powershell"
	terminalIDGitBash    = "gitbash"

	// pinnedClaudeAuthPlaceholder 只用于满足 Claude Code 的认证字段，代理会覆盖上游认证头。
	pinnedClaudeAuthPlaceholder = "code-switch-pinned"
	terminalScriptDirName       = "terminal"
)

// terminalOptionsForPlatform 返回指定平台可在设置中选择的终端，顺序即下拉顺序。
func terminalOptionsForPlatform(goos string) []string {
	switch goos {
	case "darwin":
		return []string{terminalIDTerminal, terminalIDITerm2, terminalIDGhostty}
	case "windows":
		return []string{terminalIDWT, terminalIDCmd, terminalIDPowerShell, terminalIDGitBash}
	default:
		return []string{}
	}
}

// defaultTerminalForPlatform 返回平台默认终端，不支持的平台返回空字符串。
func defaultTerminalForPlatform(goos string) string {
	options := terminalOptionsForPlatform(goos)
	if len(options) == 0 {
		return ""
	}
	return options[0]
}

// resolveTerminalID 将设置值解析为当前平台可用的终端 ID；空值使用平台默认，不在列表内则报错。
func resolveTerminalID(preferred string, goos string) (string, error) {
	options := terminalOptionsForPlatform(goos)
	if len(options) == 0 {
		return "", errors.New("当前平台暂不支持打开终端")
	}
	trimmed := strings.TrimSpace(preferred)
	if trimmed == "" {
		return options[0], nil
	}
	for _, option := range options {
		if option == trimmed {
			return option, nil
		}
	}
	return "", fmt.Errorf("终端 %q 不适用于当前平台", trimmed)
}

// pinnedClaudeBaseURL 生成固定供应商的代理地址，Claude Code 会在其后拼接 /v1/messages。
func pinnedClaudeBaseURL(relayAddr string, providerID int64) string {
	return fmt.Sprintf("%s/pin/claude/%d", relayBaseURLFromAddr(relayAddr), providerID)
}

// buildClaudePinSettingsJSON 生成只含代理地址和占位 Token 的 settings 片段，通过 --settings 注入。
func buildClaudePinSettingsJSON(baseURL string) string {
	return fmt.Sprintf(`{"env":{"ANTHROPIC_BASE_URL":%s,"ANTHROPIC_AUTH_TOKEN":%s}}`,
		jsonStringLiteral(baseURL), jsonStringLiteral(pinnedClaudeAuthPlaceholder))
}

// buildPOSIXLaunchScript 生成 macOS/Linux 启动脚本：进入目录后用用户登录 Shell 加载 PATH 并启动 claude。
func buildPOSIXLaunchScript(dir string, pinSettingsPath string) string {
	inner := "exec claude --settings " + shellQuote(pinSettingsPath)
	return "#!/bin/bash\n" +
		"cd -- " + shellQuote(dir) + " || exit 1\n" +
		"exec \"${SHELL:-/bin/zsh}\" -ilc " + shellQuote(inner) + "\n"
}

// buildWindowsLaunchScript 生成 Windows 批处理：进入目录后启动 claude。
func buildWindowsLaunchScript(dir string, pinSettingsPath string) string {
	return "@echo off\r\n" +
		"cd /d \"" + dir + "\"\r\n" +
		"claude --settings \"" + pinSettingsPath + "\"\r\n"
}

// buildTerminalCommand 返回在指定终端中执行脚本的命令名与参数，不会真正启动进程。
func buildTerminalCommand(terminalID string, goos string, dir string, scriptPath string, pinPath string) (string, []string, error) {
	switch goos {
	case "darwin":
		shellCommand := "/bin/bash " + shellQuote(scriptPath)
		switch terminalID {
		case terminalIDTerminal:
			// 经 Launch Services 打开 .command 文件，不依赖「自动化」授权
			return "open", []string{"-a", "Terminal", scriptPath}, nil
		case terminalIDITerm2:
			return "osascript", []string{
				"-e", `tell application "iTerm"`,
				"-e", "activate",
				"-e", "create window with default profile command " + appleScriptQuote(shellCommand),
				"-e", "end tell",
			}, nil
		case terminalIDGhostty:
			return "open", []string{"-na", "Ghostty", "--args", "-e", "/bin/bash", scriptPath}, nil
		}
	case "windows":
		switch terminalID {
		case terminalIDWT:
			// 统一经 cmd start 启动 GUI 程序，避免 SW_HIDE 隐藏新窗口
			return "cmd", []string{"/c", "start", "", "wt", "-d", dir, "cmd", "/k", scriptPath}, nil
		case terminalIDCmd:
			return "cmd", []string{"/c", "start", "", "cmd", "/k", scriptPath}, nil
		case terminalIDPowerShell:
			return "cmd", []string{"/c", "start", "", "powershell", "-NoExit", "-Command", "& " + psQuote(scriptPath)}, nil
		case terminalIDGitBash:
			// Git Bash 直接执行 claude 命令，结束后保留交互 Shell，与其他终端的窗口行为一致
			inner := "claude --settings " + shellQuote(toPOSIXPath(pinPath)) + "; exec bash -i"
			return "cmd", []string{"/c", "start", "", gitBashExecutable(), "--cd=" + dir, "-c", inner}, nil
		}
	}
	return "", nil, fmt.Errorf("终端 %q 不适用于当前平台", terminalID)
}

// gitBashExecutable 返回 Git Bash 启动器路径，默认安装位置可由 GIT_INSTALL_ROOT 覆盖。
func gitBashExecutable() string {
	if root := strings.TrimSpace(os.Getenv("GIT_INSTALL_ROOT")); root != "" {
		return filepath.Join(root, "git-bash.exe")
	}
	return `C:\Program Files\Git\git-bash.exe`
}

// toPOSIXPath 将 Windows 路径转换为 Git Bash 可识别的 /c/... 形式。
func toPOSIXPath(path string) string {
	normalized := strings.ReplaceAll(path, `\`, "/")
	if len(normalized) >= 2 && normalized[1] == ':' {
		return "/" + strings.ToLower(normalized[:1]) + normalized[2:]
	}
	return normalized
}

// shellQuote 用单引号包裹 POSIX Shell 参数，内部单引号转义。
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// psQuote 用单引号包裹 PowerShell 参数，内部单引号加倍转义。
func psQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

// appleScriptQuote 生成 AppleScript 字符串字面量，转义反斜杠与双引号。
func appleScriptQuote(value string) string {
	escaped := strings.ReplaceAll(value, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// jsonStringLiteral 生成 JSON 字符串字面量，避免手拼引号导致 JSON 非法。
func jsonStringLiteral(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// TerminalLaunchService 负责「打开终端」：生成固定供应商的启动脚本并在所选终端中执行。
type TerminalLaunchService struct {
	app         *application.App
	appSettings *AppSettingsService
	providers   *ProviderService
	relayAddr   string
	homeDirFunc func() (string, error)
}

// NewTerminalLaunchService 创建终端启动服务，relayAddr 为代理实际监听地址。
func NewTerminalLaunchService(appSettings *AppSettingsService, providers *ProviderService, relayAddr string) *TerminalLaunchService {
	return &TerminalLaunchService{
		appSettings: appSettings,
		providers:   providers,
		relayAddr:   relayAddr,
		homeDirFunc: os.UserHomeDir,
	}
}

// SetApp 注入 Wails 应用实例，用于弹出目录选择框。
func (s *TerminalLaunchService) SetApp(app *application.App) {
	s.app = app
}

// GetTerminalPlatform 返回当前平台标识（darwin / windows / linux），供设置页决定展示哪组终端。
func (s *TerminalLaunchService) GetTerminalPlatform() string {
	return runtime.GOOS
}

// GetTerminalOptions 返回当前平台可选终端 ID 列表。
func (s *TerminalLaunchService) GetTerminalOptions() []string {
	return terminalOptionsForPlatform(runtime.GOOS)
}

// GetPreferredTerminal 返回生效的终端 ID：已保存且适用于当前平台则用保存值，否则用平台默认。
func (s *TerminalLaunchService) GetPreferredTerminal() string {
	settings, err := s.appSettings.GetAppSettings()
	if err != nil {
		return defaultTerminalForPlatform(runtime.GOOS)
	}
	terminalID, err := resolveTerminalID(settings.PreferredTerminal, runtime.GOOS)
	if err != nil {
		return defaultTerminalForPlatform(runtime.GOOS)
	}
	return terminalID
}

// SetPreferredTerminal 保存终端选择，只接受当前平台列表中的值。
func (s *TerminalLaunchService) SetPreferredTerminal(terminalID string) error {
	resolved, err := resolveTerminalID(terminalID, runtime.GOOS)
	if err != nil {
		return err
	}
	settings, err := s.appSettings.GetAppSettings()
	if err != nil {
		return err
	}
	settings.PreferredTerminal = resolved
	_, err = s.appSettings.SaveAppSettings(settings)
	return err
}

// PickClaudeTerminalDirectory 弹出目录选择框，defaultDir 有效时作为初始目录（即最近使用的目录）；取消时返回空字符串。
func (s *TerminalLaunchService) PickClaudeTerminalDirectory(defaultDir string) (string, error) {
	if s.app == nil {
		return "", errors.New("应用尚未就绪，无法打开目录选择框")
	}
	dialog := s.app.Dialog.OpenFile().
		SetTitle("选择终端工作目录").
		CanChooseDirectories(true).
		CanChooseFiles(false)
	// 历史目录可能已被删除，只有仍存在的绝对路径才作为初始目录
	if dir := strings.TrimSpace(defaultDir); filepath.IsAbs(dir) {
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			dialog = dialog.SetDirectory(dir)
		}
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		// 用户取消时对话框返回错误，视为未选择
		return "", nil
	}
	return path, nil
}

// OpenClaudeTerminal 在所选目录中打开终端，并以指定供应商启动 Claude Code。
func (s *TerminalLaunchService) OpenClaudeTerminal(providerID int64, cwd string) error {
	goos := runtime.GOOS
	terminalID, err := resolveTerminalID(s.GetPreferredTerminal(), goos)
	if err != nil {
		return err
	}

	dir := strings.TrimSpace(cwd)
	if dir == "" || !filepath.IsAbs(dir) {
		return errors.New("请选择有效的工作目录")
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("工作目录不存在：%s", dir)
	}

	provider, err := s.findClaudeProvider(providerID)
	if err != nil {
		return err
	}

	scriptDir, err := s.ensureTerminalScriptDir()
	if err != nil {
		return err
	}

	pinPath := filepath.Join(scriptDir, fmt.Sprintf("claude-pin-%d.json", provider.ID))
	if err := os.WriteFile(pinPath, []byte(buildClaudePinSettingsJSON(pinnedClaudeBaseURL(s.relayAddr, provider.ID))), 0o600); err != nil {
		return fmt.Errorf("写入终端配置失败: %w", err)
	}

	scriptPath, scriptContent := launchScriptFor(goos, scriptDir, dir, pinPath, provider.ID)
	if err := os.WriteFile(scriptPath, []byte(scriptContent), 0o700); err != nil {
		return fmt.Errorf("写入启动脚本失败: %w", err)
	}

	name, args, err := buildTerminalCommand(terminalID, goos, dir, scriptPath, pinPath)
	if err != nil {
		return err
	}
	return runTerminalLauncher(name, args)
}

// terminalLauncherWaitTimeout 启动器等待上限：超时仍未退出（例如系统弹出授权框）视为已交给终端处理。
const terminalLauncherWaitTimeout = 10 * time.Second

// runTerminalLauncher 执行终端启动命令并等待其退出；非零退出码时返回标准错误输出，避免失败被误报为成功。
func runTerminalLauncher(name string, args []string) error {
	var output bytes.Buffer
	cmd := hideWindowCmd(name, args...)
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动终端失败: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			message := strings.TrimSpace(output.String())
			if message == "" {
				message = err.Error()
			}
			return fmt.Errorf("打开终端失败: %s", message)
		}
		return nil
	case <-time.After(terminalLauncherWaitTimeout):
		return nil
	}
}

// findClaudeProvider 查找可用于终端的 Claude 供应商：必须存在、已启用，且不是官方账号类。
func (s *TerminalLaunchService) findClaudeProvider(providerID int64) (Provider, error) {
	if providerID <= 0 {
		return Provider{}, errors.New("供应商缺少有效 ID，请先保存该供应商后再打开终端")
	}
	if s.providers == nil {
		return Provider{}, errors.New("供应商服务未初始化")
	}
	providers, err := s.providers.LoadProviders("claude")
	if err != nil {
		return Provider{}, fmt.Errorf("读取供应商失败: %w", err)
	}
	for _, provider := range providers {
		if provider.ID != providerID {
			continue
		}
		if provider.Category == "official" {
			return Provider{}, errors.New("官方账号供应商暂不支持打开终端")
		}
		if !provider.Enabled {
			return Provider{}, errors.New("供应商已停用，请先启用后再打开终端")
		}
		return provider, nil
	}
	return Provider{}, fmt.Errorf("供应商 %d 不存在", providerID)
}

// ensureTerminalScriptDir 返回 ~/.code-switch/terminal，目录权限仅当前用户可访问。
func (s *TerminalLaunchService) ensureTerminalScriptDir() (string, error) {
	home, err := s.homeDirFunc()
	if err != nil {
		return "", fmt.Errorf("无法定位用户目录: %w", err)
	}
	dir := filepath.Join(home, appSettingsDir, terminalScriptDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("创建终端目录失败: %w", err)
	}
	return dir, nil
}

// launchScriptFor 返回平台对应的启动脚本路径与内容。
func launchScriptFor(goos string, scriptDir string, dir string, pinPath string, providerID int64) (string, string) {
	if goos == "windows" {
		return filepath.Join(scriptDir, launchScriptName(providerID, dir, ".bat")), buildWindowsLaunchScript(dir, pinPath)
	}
	return filepath.Join(scriptDir, launchScriptName(providerID, dir, ".command")), buildPOSIXLaunchScript(dir, pinPath)
}

// launchScriptName 按供应商与目录生成脚本文件名，同一供应商在不同目录下连续启动时不会互相覆盖。
func launchScriptName(providerID int64, dir string, ext string) string {
	hasher := fnv.New32a()
	_, _ = hasher.Write([]byte(dir))
	return fmt.Sprintf("launch-claude-%d-%08x%s", providerID, hasher.Sum32(), ext)
}
