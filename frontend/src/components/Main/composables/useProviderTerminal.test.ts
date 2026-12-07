/**
 * @name: 供应商打开终端组合式函数测试
 * @Descripttion: 验证最近目录的清洗与存储，以及取消选择、成功打开、失败提示三种流程。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-07 16:20:00
 * @LastEditTime: 2026-12-07 16:20:00
 * @FilePath: frontend/src/components/Main/composables/useProviderTerminal.test.ts
 */

// @vitest-environment happy-dom

import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AutomationCard } from '../../../data/cards'
import type { TranslateFn } from '../types'
import {
  MAX_RECENT_TERMINAL_DIRS,
  RECENT_TERMINAL_DIRS_STORAGE_KEY,
  loadRecentTerminalDirs,
  normalizeRecentTerminalDirs,
  pushRecentTerminalDir,
  saveRecentTerminalDirs,
  useProviderTerminal,
} from './useProviderTerminal'

const terminalMocks = vi.hoisted(() => ({
  pickClaudeTerminalDirectory: vi.fn(),
  openClaudeTerminal: vi.fn(),
}))

vi.mock('../../../services/terminalLaunch', () => ({
  pickClaudeTerminalDirectory: terminalMocks.pickClaudeTerminalDirectory,
  openClaudeTerminal: terminalMocks.openClaudeTerminal,
}))

const card = { id: 42, name: 'Demo' } as unknown as AutomationCard
const t = ((key: string) => key) as unknown as TranslateFn

describe('normalizeRecentTerminalDirs', () => {
  it('keeps only unique non-empty strings and caps the list length', () => {
    const input = [' /a ', '', 7, '/a', '/b', null, '/c', '/d', '/e', '/f']
    const result = normalizeRecentTerminalDirs(input)

    expect(result).toEqual(['/a', '/b', '/c', '/d', '/e'])
    expect(result.length).toBe(MAX_RECENT_TERMINAL_DIRS)
  })

  it('returns an empty list for non-array values', () => {
    expect(normalizeRecentTerminalDirs('/a')).toEqual([])
    expect(normalizeRecentTerminalDirs(undefined)).toEqual([])
  })
})

describe('pushRecentTerminalDir', () => {
  it('moves the used directory to the front without duplicates', () => {
    expect(pushRecentTerminalDir(['/a', '/b', '/c'], '/b')).toEqual(['/b', '/a', '/c'])
  })

  it('drops the oldest entry when the limit is exceeded', () => {
    const full = ['/1', '/2', '/3', '/4', '/5']
    expect(pushRecentTerminalDir(full, '/new')).toEqual(['/new', '/1', '/2', '/3', '/4'])
  })

  it('ignores blank directories', () => {
    expect(pushRecentTerminalDir(['/a'], '   ')).toEqual(['/a'])
  })
})

describe('recent directory storage', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('round-trips the normalized list through localStorage', () => {
    saveRecentTerminalDirs(['/x', '/x', '/y'])

    expect(window.localStorage.getItem(RECENT_TERMINAL_DIRS_STORAGE_KEY)).toBe('["/x","/y"]')
    expect(loadRecentTerminalDirs()).toEqual(['/x', '/y'])
  })

  it('falls back to an empty list when stored JSON is corrupted', () => {
    window.localStorage.setItem(RECENT_TERMINAL_DIRS_STORAGE_KEY, '{not json')

    expect(loadRecentTerminalDirs()).toEqual([])
  })
})

describe('useProviderTerminal', () => {
  const showToast = vi.fn()

  beforeEach(() => {
    window.localStorage.clear()
    terminalMocks.pickClaudeTerminalDirectory.mockReset()
    terminalMocks.openClaudeTerminal.mockReset()
    showToast.mockReset()
  })

  it('does nothing when the user cancels directory selection', async () => {
    terminalMocks.pickClaudeTerminalDirectory.mockResolvedValue('')
    const { openProviderTerminal } = useProviderTerminal({ t, showToast })

    await openProviderTerminal(card)

    expect(terminalMocks.openClaudeTerminal).not.toHaveBeenCalled()
    expect(showToast).not.toHaveBeenCalled()
  })

  it('opens the terminal from the most recent directory and records the choice', async () => {
    saveRecentTerminalDirs(['/recent'])
    terminalMocks.pickClaudeTerminalDirectory.mockResolvedValue('/picked')
    terminalMocks.openClaudeTerminal.mockResolvedValue(undefined)
    const { openProviderTerminal } = useProviderTerminal({ t, showToast })

    await openProviderTerminal(card)

    expect(terminalMocks.pickClaudeTerminalDirectory).toHaveBeenCalledWith('/recent')
    expect(terminalMocks.openClaudeTerminal).toHaveBeenCalledWith(42, '/picked')
    expect(loadRecentTerminalDirs()).toEqual(['/picked', '/recent'])
    expect(showToast).toHaveBeenCalledWith('components.main.providerTerminal.opened', 'success')
  })

  it('shows the backend error and keeps recent directories when opening fails', async () => {
    terminalMocks.pickClaudeTerminalDirectory.mockResolvedValue('/picked')
    terminalMocks.openClaudeTerminal.mockRejectedValue(new Error('固定的供应商当前不可用'))
    const { openProviderTerminal } = useProviderTerminal({ t, showToast })

    await openProviderTerminal(card)

    expect(showToast).toHaveBeenCalledWith('固定的供应商当前不可用', 'error')
    expect(loadRecentTerminalDirs()).toEqual([])
  })

  it('reports directory dialog failures as errors', async () => {
    terminalMocks.pickClaudeTerminalDirectory.mockRejectedValue(new Error('对话框不可用'))
    const { openProviderTerminal } = useProviderTerminal({ t, showToast })

    await openProviderTerminal(card)

    expect(terminalMocks.openClaudeTerminal).not.toHaveBeenCalled()
    expect(showToast).toHaveBeenCalledWith('对话框不可用', 'error')
  })
})
