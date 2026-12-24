/**
 * @name: 供应商额度卡片展示
 * @Descripttion: 区分钱包与套餐窗口，计算余额颜色及更新时间。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:49:06
 * @LastEditTime: 2026-12-24 10:49:06
 * @FilePath: frontend/src/components/Main/utils/providerQuotaCardDisplay.ts
 */
import type { ProviderQuotaDisplayItem, TranslateFn } from '../types'
import { formatQuotaUsagePercent } from './providerQuotaDisplay'

const isFiniteNumber = (value: unknown): value is number => (
  typeof value === 'number' && Number.isFinite(value)
)

/**
 * 上游同时返回了已用量和总量（如 NewAPI 的 used/total）时，
 * 货币额度应按“已用 / 总量”的进度条展示，而不是只显示剩余的余额卡片。
 */
export const hasProviderQuotaTrackedUsage = (
  item: Pick<ProviderQuotaDisplayItem, 'total' | 'used' | 'unlimited'>,
) => (
  item.unlimited !== true
  && isFiniteNumber(item.total) && item.total > 0
  && isFiniteNumber(item.used) && item.used > 0
)

const usageWindowKeys = new Set(['key_limit', 'five_hour', 'weekly', 'monthly'])

const quotaWindowOrder = [
  'five_hour', 'daily', 'weekly', 'seven_day', 'monthly', 'kimi_month_total', 'kimi_month_code', 'total',
]

const quotaWindowRank = (key: string) => {
  const index = quotaWindowOrder.indexOf(key)
  return index === -1 ? quotaWindowOrder.length : index
}

/** 按周期从短到长排列，未知窗口保持原有相对顺序并排在最后。 */
export const sortProviderQuotaWindows = <T extends Pick<ProviderQuotaDisplayItem, 'key'>>(items: T[]) => (
  [...items].sort((a, b) => quotaWindowRank(a.key) - quotaWindowRank(b.key))
)

/** Kimi 月总额度与月编程额度的用量和重置时间都一致时，只保留月总额度。 */
export const mergeDuplicateKimiMonthlyQuotas = <
  T extends Pick<ProviderQuotaDisplayItem, 'key' | 'progressRatio' | 'nextReset'>,
>(items: T[]) => {
  const total = items.find((item) => item.key === 'kimi_month_total')
  if (!total) return items
  return items.filter((item) => (
    item.key !== 'kimi_month_code'
    || formatQuotaUsagePercent(item) !== formatQuotaUsagePercent(total)
    || item.nextReset?.getTime() !== total.nextReset?.getTime()
  ))
}

export const isProviderQuotaBalanceItem = (
  item: Pick<ProviderQuotaDisplayItem, 'key' | 'valueMode' | 'nextReset' | 'queriedAt' | 'invalidMessage' | 'total' | 'used' | 'unlimited' | 'isWallet'>,
) => (
  !isProviderQuotaErrorItem(item)
  && item.valueMode === 'currency'
  && item.nextReset === null
  && isFiniteNumber(item.queriedAt)
  && (item.isWallet || item.unlimited || (
    !hasProviderQuotaTrackedUsage(item)
    && !(item.total > 0 && usageWindowKeys.has(item.key))
  ))
)

export const isProviderQuotaErrorItem = (
  item: Pick<ProviderQuotaDisplayItem, 'invalidMessage' | 'total' | 'used' | 'nextReset' | 'queriedAt'>,
) => (
  `${item.invalidMessage ?? ''}`.trim().length > 0
  && (!isFiniteNumber(item.total) || item.total <= 0)
  && (!isFiniteNumber(item.used) || item.used <= 0)
  && item.nextReset === null
  && isFiniteNumber(item.queriedAt)
)

export const getProviderQuotaVisibleNote = (
  item: Pick<ProviderQuotaDisplayItem, 'refreshErrorMessage' | 'invalidMessage' | 'extra'>,
) => (
  [
    `${item.refreshErrorMessage ?? ''}`.trim(),
    `${item.invalidMessage ?? ''}`.trim(),
    `${item.extra ?? ''}`.trim(),
  ]
    .filter(Boolean)
    .join(' · ')
)

export const isProviderQuotaRefreshErrored = (
  item: Pick<ProviderQuotaDisplayItem, 'refreshErrorMessage'>,
) => (
  `${item.refreshErrorMessage ?? ''}`.trim().length > 0
)

export const getProviderQuotaRemainingValue = (
  item: Pick<ProviderQuotaDisplayItem, 'total' | 'used'>,
) => {
  const total = isFiniteNumber(item.total) ? item.total : 0
  const used = isFiniteNumber(item.used) ? item.used : 0
  return Math.max(total - used, 0)
}

export const getProviderQuotaBalanceTone = (
  item: Pick<ProviderQuotaDisplayItem, 'total' | 'used' | 'unlimited' | 'invalidMessage'>,
) => {
  if (`${item.invalidMessage ?? ''}`.trim()) {
    return 'invalid'
  }

  if (item.unlimited === true) {
    return 'healthy'
  }

  const remaining = getProviderQuotaRemainingValue(item)
  const total = isFiniteNumber(item.total) && item.total > 0
    ? item.total
    : remaining

  if (remaining <= 0) {
    return 'danger'
  }

  if (total > 0 && remaining < total * 0.1) {
    return 'warning'
  }

  return 'healthy'
}

export const formatProviderQuotaRelativeUpdatedAt = (
  queriedAt: number | undefined,
  now: number,
  t: TranslateFn,
) => {
  if (!isFiniteNumber(queriedAt)) {
    return t('components.main.providers.quotaNeverUpdated')
  }

  const safeNow = isFiniteNumber(now) ? now : Date.now()
  const diffSeconds = Math.max(Math.floor((safeNow - queriedAt) / 1000), 0)

  if (diffSeconds < 60) {
    return t('components.main.providers.quotaUpdatedJustNow')
  }

  if (diffSeconds < 3600) {
    return t('components.main.providers.quotaUpdatedMinutesAgo', {
      count: Math.floor(diffSeconds / 60),
    })
  }

  if (diffSeconds < 86_400) {
    return t('components.main.providers.quotaUpdatedHoursAgo', {
      count: Math.floor(diffSeconds / 3600),
    })
  }

  return t('components.main.providers.quotaUpdatedDaysAgo', {
    count: Math.floor(diffSeconds / 86_400),
  })
}
