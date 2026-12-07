<!--
@name: 打开终端功能变更
@Descripttion: 记录供应商卡片「打开终端」的实现、固定供应商代理路由、启动脚本与密钥处理、影响范围与验证结果。
@version: 1.0.0
@Author: sm
@Date: 2026-12-07 18:02:00
@LastEditTime: 2026-12-07 18:02:00
@FilePath: doc/changes/2026-12-07-1802-terminal-launch.md
-->

# 打开终端功能变更

变更时间为 2026-12-07 18:02:00（Asia/Shanghai，UTC+08:00）。

发布版本为 v2.12.6，同步各平台构建元数据和版本更新说明。

## 需求背景

希望在某个供应商的卡片上直接打开终端运行 Claude Code，并固定使用该供应商，不参与降级切换。终端中的进程不应拿到真实 API Key。

## 变更内容

### 代理：固定供应商路由

- 新增 `POST /pin/claude/:providerRef/v1/messages`，只使用指定供应商。
- 固定供应商不可用时直接返回 503，不切换到其他供应商。
- 当前只覆盖 `/v1/messages`，`/v1/models` 未做固定。

### 终端启动：`services/terminal_launch_service.go`

- `TerminalLaunchService` 已在 `main.go` 注册。
- 终端中的 `claude` 通过 `--settings` 注入代理地址与占位 Token，真实 Key 不进入终端环境变量或脚本。
- 启动脚本保存在 `~/.code-switch/terminal`，执行后不删除，文件不含密钥。脚本名包含目录哈希，同一供应商在不同目录下连续启动不会互相覆盖。
- 终端程序按平台启动方式：
  - macOS Terminal.app 使用 `open -a Terminal <x.command>`，不依赖 AppleEvents 授权。
  - macOS iTerm2 仍使用 `osascript`，需要自动化授权。
  - Windows 的 `wt` 与 Git Bash 统一经 `cmd /c start ""` 启动，避免 `SW_HIDE` 隐藏窗口。
- 启动器非零退出时返回标准错误输出，避免失败被误报为成功。等待超过 10 秒仍未退出时视为已交给终端处理。
- 供应商 ID 小于等于 0 时拒绝打开终端。

### 设置持久化

- `AppSettings` 新增 `preferred_terminal`。
- 通用设置保存时会回填 `preferred_terminal`。General 页的 payload 为手工拼装，若不回填，保存会清空终端偏好。

### 前端

- Claude 分组、非官方供应商的卡片显示「打开终端」按钮。
- 选择目录后打开终端，成功后记录最近目录。原生选择框以最近目录作为初始位置，没有最近目录列表 UI。
- 设置页按平台显示终端下拉：macOS 为 Terminal / iTerm2 / Ghostty，Windows 为 Windows Terminal / cmd / PowerShell / Git Bash。
- `zh.json`、`en.json` 文案同步。
- `frontend/bindings/codeswitch/services/index.ts` 的导出为手工补充。生成器会去掉头部注释并带入无关的过期绑定，因此不直接覆盖。

## 影响范围

- 仅影响新增的固定供应商路由与「打开终端」入口，已有的 `/v1/messages` 降级路由行为不变。
- 项目 `go.mod` 实际锁定 Wails `v3.0.0-beta.6`，与 CLAUDE.md 中记载的 `v3.0.0-alpha.38` 不一致，本次未调整。

## 验证结果

- Go：终端相关用例 15 个全部通过，包括启动器失败用例。`go vet` 通过，`gofmt` 对改动文件无输出。
- 前端：`pnpm test:unit` 通过（79 个文件，621 项）。`vue-tsc --noEmit` 无错误。
- 全量 `go test ./services/` 中，`TestProviderServiceConcurrentSavesReconcileLatestClaudeSubagentModel` 偶发超时。干净 HEAD 的 3 次运行中同样失败 1 次，单独运行 3/3 通过，与本次改动无关。
- 未运行 lint，未执行构建，未启动应用。

## 未验证范围

- Ghostty、iTerm2 以及全部 Windows 终端尚未在对应环境中实测。
- 手动测试步骤：
  1. 在设置页选择终端程序。
  2. 点击某张 Claude 供应商卡片的「打开终端」，选择目录。
  3. 在终端中运行 `claude` 并发送消息，请求日志中的供应商应为该卡片对应的供应商。
  4. 停用或拉黑该供应商后再发请求，应直接报错，且不切换到其他供应商。
- 打包版 `build/darwin/Info.plist` 未包含 `NSAppleEventsUsageDescription`，iTerm2 的自动化授权说明尚未配置。`build-assets` 会重新生成该文件，手工修改不会保留。
