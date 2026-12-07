/**
 * @name: 打开终端接口
 * @Descripttion: 通过 Wails 调用终端启动服务，包括终端选择、工作目录选择与以固定供应商启动 Claude Code。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-07 16:00:00
 * @LastEditTime: 2026-12-07 16:00:00
 * @FilePath: frontend/src/services/terminalLaunch.ts
 */
import { Call, type CancellablePromise } from '@wailsio/runtime'

const SERVICE_NAME = 'codeswitch/services.TerminalLaunchService'

/** 返回当前平台标识（darwin / windows / linux），设置页据此决定展示哪组终端。 */
export function getTerminalPlatform(): CancellablePromise<string> {
  return Call.ByName(`${SERVICE_NAME}.GetTerminalPlatform`)
}

/** 返回当前平台可选终端 ID 列表，顺序即下拉顺序；Linux 为空数组。 */
export function getTerminalOptions(): CancellablePromise<string[]> {
  return Call.ByName(`${SERVICE_NAME}.GetTerminalOptions`)
}

/** 返回生效的终端 ID。 */
export function getPreferredTerminal(): CancellablePromise<string> {
  return Call.ByName(`${SERVICE_NAME}.GetPreferredTerminal`)
}

/** 保存终端选择，后端只接受当前平台列表中的值。 */
export function setPreferredTerminal(terminalId: string): CancellablePromise<void> {
  return Call.ByName(`${SERVICE_NAME}.SetPreferredTerminal`, terminalId)
}

/**
 * 弹出目录选择框。defaultDir 为最近使用的目录，作为选择框的初始位置。
 * 用户取消时返回空字符串。
 */
export function pickClaudeTerminalDirectory(defaultDir: string): CancellablePromise<string> {
  return Call.ByName(`${SERVICE_NAME}.PickClaudeTerminalDirectory`, defaultDir)
}

/** 在指定目录打开终端，并以该供应商（经本地代理固定）启动 Claude Code。 */
export function openClaudeTerminal(providerId: number, cwd: string): CancellablePromise<void> {
  return Call.ByName(`${SERVICE_NAME}.OpenClaudeTerminal`, providerId, cwd)
}
