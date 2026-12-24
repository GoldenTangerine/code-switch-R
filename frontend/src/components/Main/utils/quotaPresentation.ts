/**
 * @name: 额度显示偏好和消耗速度
 * @Descripttion: 为供应商卡片与托盘提供共用的用量方向和周期进度计算。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:45:02
 * @LastEditTime: 2026-12-24 10:45:02
 * @FilePath: frontend/src/components/Main/utils/quotaPresentation.ts
 */
import { ref } from 'vue'
import type { ProviderQuotaDisplayItem } from '../types'
import { formatQuotaUsagePercent, getQuotaProgressPercent } from './providerQuotaDisplay'

const displayKey = 'app-settings-quotaDisplay'
const paceKey = 'app-settings-quotaPace'
export const quotaDisplayModes = ['used', 'remaining'] as const
type DisplayMode = typeof quotaDisplayModes[number]
export const quotaDisplay = ref<DisplayMode>('used')
export const quotaPaceEnabled = ref(true)

export function loadQuotaPresentation() {
  if (typeof localStorage === 'undefined') return
  quotaDisplay.value = localStorage.getItem(displayKey) === 'remaining' ? 'remaining' : 'used'
  quotaPaceEnabled.value = localStorage.getItem(paceKey) !== 'false'
}

export function setQuotaDisplay(mode: DisplayMode) {
  quotaDisplay.value = mode
  localStorage.setItem(displayKey, mode)
}

export function setQuotaPace(enabled: boolean) {
  quotaPaceEnabled.value = enabled
  localStorage.setItem(paceKey, String(enabled))
}

export function isPresentationKey(key: string) {
  return key === displayKey || key === paceKey
}

loadQuotaPresentation()

const day = 86_400_000
const monthlyWindows = new Set(['monthly', 'kimi_month_total', 'kimi_month_code'])
const windows: Record<string, number> = {
  five_hour: 5 * 3_600_000,
  daily: day,
  weekly: 7 * day,
  seven_day: 7 * day,
}

type QuotaWindow = Pick<ProviderQuotaDisplayItem, 'key' | 'periodStart' | 'nextReset' | 'resetISO' |
  'queriedAt' | 'sampledAt' | 'progressRatio' | 'estimate' | 'total' | 'unlimited'>

function periodDuration(item: QuotaWindow, end: number) {
  if (item.periodStart) return end - Date.parse(item.periodStart)
  if (!monthlyWindows.has(item.key)) return windows[item.key]
  // 保留供应商原时区的续费日。短月末尾无法确定上个月被截断的日期。
  const date = item.resetISO?.match(/^(\d{4}-\d{2}-\d{2})(?:T| |$)/)
  const reset = new Date(date ? Date.parse(date[1]) : end)
  const year = reset.getUTCFullYear()
  const month = reset.getUTCMonth()
  const renewal = reset.getUTCDate()
  const priorDays = new Date(Date.UTC(year, month, 0)).getUTCDate()
  const monthDays = new Date(Date.UTC(year, month + 1, 0)).getUTCDate()
  if (renewal === monthDays && priorDays > monthDays) return undefined
  return Math.max(renewal, priorDays) * day
}

export type QuotaPace = {
  status: 'behind' | 'normal' | 'ahead' | 'fast'
  elapsed: number
  marker?: number
  runsOutAt?: number
}

export function quotaPace(item: QuotaWindow, now: number, mode: DisplayMode): QuotaPace | undefined {
  const used = item.progressRatio * 100
  if (item.unlimited || !(item.total > 0) || !(used >= 0 && Math.round(used) < 100)) return
  const end = item.nextReset?.getTime()
  if (end === undefined) {
    return used === 0 && (windows[item.key] || monthlyWindows.has(item.key))
      ? { status: 'behind', elapsed: 0 }
      : undefined
  }
  if (!(end > now) || item.estimate === 'projected') return
  const duration = periodDuration(item, end)
  if (!duration || !Number.isFinite(duration) || duration <= 0) return
  // 用量读数与时间基准必须在同一时刻，后台旧快照不能随时钟逐渐变得宽裕。
  const sampled = item.sampledAt ?? item.queriedAt
  const at = sampled && sampled > 0 ? Math.min(now, sampled) : now
  const elapsedMs = duration - (end - at)
  if (!(elapsedMs > 0 && elapsedMs < duration)) return
  const percent = 100 * elapsedMs / duration
  const elapsed = Math.round(percent)
  const delta = Math.round(used) - elapsed
  const runsOutAt = used > 0 ? at + elapsedMs * (100 - used) / used : Infinity
  return {
    elapsed,
    marker: mode === 'used' ? percent : 100 - percent,
    status: delta >= 20 ? 'fast' : delta > 2 ? 'ahead' : delta < -2 ? 'behind' : 'normal',
    runsOutAt: delta > 2 && runsOutAt < end ? runsOutAt : undefined,
  }
}

export function presentQuota(item: QuotaWindow, now: number) {
  const mode = quotaDisplay.value
  const value = mode === 'used' ? item : { progressRatio: 1 - item.progressRatio }
  return {
    width: getQuotaProgressPercent(value),
    text: formatQuotaUsagePercent(value),
    pace: quotaPaceEnabled.value ? quotaPace(item, now, mode) : undefined,
  }
}
