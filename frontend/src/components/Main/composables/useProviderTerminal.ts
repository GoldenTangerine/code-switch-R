/**
 * @name: 供应商打开终端组合式函数
 * @Descripttion: 处理卡片「打开终端」流程：选择工作目录、记录最近目录，并以该供应商启动 Claude Code 终端。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-07 16:05:00
 * @LastEditTime: 2026-12-07 16:05:00
 * @FilePath: frontend/src/components/Main/composables/useProviderTerminal.ts
 */
import type { AutomationCard } from '../../../data/cards'
import { openClaudeTerminal, pickClaudeTerminalDirectory } from '../../../services/terminalLaunch'
import { extractErrorMessage } from '../../../utils/error'
import type { TranslateFn } from '../types'

export const RECENT_TERMINAL_DIRS_STORAGE_KEY = 'codeswitch.terminal.recentDirs'
export const MAX_RECENT_TERMINAL_DIRS = 5

/**
 * 清洗从本地存储读出的最近目录列表：只保留非空字符串，去重并截断到上限。
 * @param value 任意来源的原始值
 */
export const normalizeRecentTerminalDirs = (value: unknown): string[] => {
  if (!Array.isArray(value)) return []
  const seen = new Set<string>()
  const result: string[] = []
  for (const item of value) {
    if (typeof item !== 'string') continue
    const dir = item.trim()
    if (!dir || seen.has(dir)) continue
    seen.add(dir)
    result.push(dir)
    if (result.length >= MAX_RECENT_TERMINAL_DIRS) break
  }
  return result
}

/**
 * 将目录移动到列表首位，已存在则去重，超出上限时丢弃最旧的记录。
 * @param dirs 当前最近目录列表
 * @param dir 本次使用的目录
 */
export const pushRecentTerminalDir = (dirs: string[], dir: string): string[] => {
  const trimmed = dir.trim()
  if (!trimmed) return normalizeRecentTerminalDirs(dirs)
  return normalizeRecentTerminalDirs([trimmed, ...dirs.filter((item) => item !== trimmed)])
}

/** 读取最近目录，存储不可用或数据损坏时返回空列表。 */
export const loadRecentTerminalDirs = (): string[] => {
  try {
    const raw = window.localStorage.getItem(RECENT_TERMINAL_DIRS_STORAGE_KEY)
    return raw ? normalizeRecentTerminalDirs(JSON.parse(raw)) : []
  } catch {
    return []
  }
}

/** 保存最近目录，写入失败时静默忽略（仅影响下次默认位置）。 */
export const saveRecentTerminalDirs = (dirs: string[]): void => {
  try {
    window.localStorage.setItem(RECENT_TERMINAL_DIRS_STORAGE_KEY, JSON.stringify(normalizeRecentTerminalDirs(dirs)))
  } catch {
    // 忽略存储写入失败
  }
}

type ToastType = 'success' | 'error'

interface UseProviderTerminalOptions {
  t: TranslateFn
  showToast: (message: string, type?: ToastType) => void
}

/**
 * 供应商卡片「打开终端」的业务流程。
 * 目录选择框以最近使用的目录作为初始位置；取消选择时不做任何操作。
 */
export function useProviderTerminal(options: UseProviderTerminalOptions) {
  const { t, showToast } = options

  const openProviderTerminal = async (card: AutomationCard): Promise<void> => {
    const recentDirs = loadRecentTerminalDirs()
    let selectedDir = ''
    try {
      selectedDir = await pickClaudeTerminalDirectory(recentDirs[0] ?? '')
    } catch (error) {
      showToast(extractErrorMessage(error), 'error')
      return
    }
    if (!selectedDir) return

    try {
      await openClaudeTerminal(card.id, selectedDir)
      saveRecentTerminalDirs(pushRecentTerminalDir(recentDirs, selectedDir))
      showToast(t('components.main.providerTerminal.opened', { name: card.name }), 'success')
    } catch (error) {
      showToast(extractErrorMessage(error), 'error')
    }
  }

  return { openProviderTerminal }
}
