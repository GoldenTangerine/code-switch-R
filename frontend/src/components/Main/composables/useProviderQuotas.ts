/**
 * @name: 供应商额度状态
 * @Descripttion: 管理供应商额度刷新、缓存和重置倒计时。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-11-06 16:35:58
 * @LastEditTime: 2026-11-06 16:35:58
 * @FilePath: frontend/src/components/Main/composables/useProviderQuotas.ts
 */
import { reactive, onUnmounted } from 'vue'
import type { AutomationCard } from '../../../data/cards'
import type { LogPlatform } from '../../../services/logs'
import {
  normalizeBudgetQuotaSettings,
  providerBudgetQuotaOrder,
} from '../../../utils/budgetUsage'
import {
  hasProviderQuotaQueryType,
  isPassiveProviderQuotaQueryType,
  normalizeProviderQuotaQueryConfig,
  resolveProviderQuotaAutoQueryIntervalMinutes,
  resolveProviderQuotaQueryType,
  sanitizeProviderQuotaQueryConfigForSave,
} from '../../../utils/providerQuotaQuery'
import { cardProviderRef } from '../adapters/providerCardMappers'
import type { ProviderQuotaDisplayItem, ProviderTab, TranslateFn } from '../types'
import {
  formatProviderQuotaCountdownLabel,
  hasProviderQuotaCountdownCrossedReset,
  resolveProviderQuotaSnapshot,
  type ProviderQuotaSnapshotItem,
} from '../utils/providerQuotaSnapshot'
import { resolveProviderQuotaQueryDisplay } from '../utils/providerQuotaQueryDisplay'

type UseProviderQuotasOptions = {
  t: TranslateFn
  getActiveTab: () => ProviderTab
  cards: Record<ProviderTab, AutomationCard[]>
  resolveAutoRefreshRemoteQuotaRefs?: () => Set<string>
  resolveProviderKind?: (tab: ProviderTab) => string
}

const QUOTA_REFRESH_INTERVAL_MS = 30_000
const COUNTDOWN_TICK_INTERVAL_MS = 1_000

const createQuotaDisplayMap = (): Record<ProviderTab, Record<string, ProviderQuotaDisplayItem[]>> => ({
  claude: {},
  codex: {},
  gemini: {},
  opencode: {},
  grokbuild: {},
  'claude-desktop': {},
  openclaw: {},
  hermes: {},
  pi: {},
  others: {},
})

const createQuotaRefreshStateMap = (): Record<ProviderTab, Record<string, boolean>> => ({
  claude: {},
  codex: {},
  gemini: {},
  opencode: {},
  grokbuild: {},
  'claude-desktop': {},
  openclaw: {},
  hermes: {},
  pi: {},
  others: {},
})

type RemoteQuotaCacheEntry = {
  items: ProviderQuotaSnapshotItem[]
  fetchedAt: number
  cacheIdentity: string
}

const createRemoteQuotaCacheMap = (): Record<ProviderTab, Record<string, RemoteQuotaCacheEntry>> => ({
  claude: {},
  codex: {},
  gemini: {},
  opencode: {},
  grokbuild: {},
  'claude-desktop': {},
  openclaw: {},
  hermes: {},
  pi: {},
  others: {},
})

const tabToPlatform = (tab: ProviderTab): LogPlatform | '' => {
  if (tab === 'claude' || tab === 'codex' || tab === 'gemini') return tab
  return ''
}

function buildRemoteQuotaCacheIdentity(card: AutomationCard): string {
  const normalizedConfig = normalizeProviderQuotaQueryConfig(
    card.providerQuotaQueryConfig,
    card.providerQuotaQueryType,
  )
  return JSON.stringify([
    resolveProviderQuotaQueryType(normalizedConfig ?? card.providerQuotaQueryType),
    sanitizeProviderQuotaQueryConfigForSave(normalizedConfig, card.providerQuotaQueryType) ?? null,
    String(card.apiUrl ?? '').trim(),
    String(card.apiKey ?? '').trim(),
  ])
}

function resolveRemoteQuotaCacheTTL(card: AutomationCard): number {
  if (isPassiveProviderQuotaQueryType(resolveProviderQuotaQueryType(card.providerQuotaQueryConfig ?? card.providerQuotaQueryType, card.providerQuotaQueryType))) {
    return 0
  }
  const normalizedConfig = normalizeProviderQuotaQueryConfig(
    card.providerQuotaQueryConfig,
    card.providerQuotaQueryType,
  )
  const autoQueryIntervalMinutes = resolveProviderQuotaAutoQueryIntervalMinutes(
    normalizedConfig,
    card.providerQuotaQueryType,
  )

  if (autoQueryIntervalMinutes <= 0) {
    return Number.POSITIVE_INFINITY
  }

  return autoQueryIntervalMinutes * 60_000
}

/**
 * @author sm
 * 供应商级别预算额度状态管理
 * 定时获取每个供应商各周期的已用金额，计算进度和倒计时
 */
export function useProviderQuotas(options: UseProviderQuotasOptions) {
  const { t, getActiveTab, cards, resolveAutoRefreshRemoteQuotaRefs, resolveProviderKind } = options

  // tab -> providerRef -> ProviderQuotaDisplayItem[]
  const quotaDisplayMap = reactive(createQuotaDisplayMap())
  const quotaRefreshStateMap = reactive(createQuotaRefreshStateMap())
  const remoteQuotaCacheMap = createRemoteQuotaCacheMap()
  const pendingRemote = new Map<string, string>()

  let refreshTimer: ReturnType<typeof globalThis.setInterval> | undefined
  let countdownTimer: ReturnType<typeof globalThis.setInterval> | undefined
  let lastCountdownTickAt: Date | null = null
  let refreshTask: Promise<void> | null = null
  let refreshQueued = false
  let queuedForceRemoteRefs = new Set<string>()
  let queuedScope = ''
  let queuedAutoRefreshRemoteRefs: Set<string> | null = null
  let queuedTargetRefs: Set<string> | null = null

  const cloneRemoteQuotaItems = (
    items: ProviderQuotaSnapshotItem[],
    now: Date,
  ): ProviderQuotaSnapshotItem[] => (
    items.map((item) => {
      const nextReset = item.nextReset ? new Date(item.nextReset) : null
      return {
        ...item,
        nextReset,
        countdownLabel: item.isActive
          ? formatProviderQuotaCountdownLabel(nextReset, now)
          : t('components.main.providers.quotaInactive'),
      }
    })
  )

  const buildRemoteQuotaErrorItems = ({
    queriedAt,
    message,
  }: {
    queriedAt: number
    message: string
  }): ProviderQuotaSnapshotItem[] => {
    const normalizedMessage = `${message ?? ''}`.trim() || t('components.main.providers.quotaQueryFailed')
    return [{
      key: 'remote_quota_query_error',
      label: t('components.main.providers.quotaQueryStatusLabel'),
      used: 0,
      total: 0,
      progressRatio: 0,
      countdownLabel: '',
      nextReset: null,
      queriedAt,
      trackedUsed: 0,
      adjustment: 0,
      remaining: 0,
      isActive: false,
      valueMode: 'currency',
      invalidMessage: normalizedMessage,
    }]
  }

  const resolveRemoteQuotaForCard = async ({
    card,
    tab,
    ref,
    now,
    forceRefresh,
  }: {
    card: AutomationCard
    tab: ProviderTab
    ref: string
    now: Date
    forceRefresh: boolean
  }): Promise<ProviderQuotaSnapshotItem[]> => {
    const tabCache = remoteQuotaCacheMap[tab]
    const cacheEntry = tabCache[ref]
    const cacheIdentity = buildRemoteQuotaCacheIdentity(card)
    const cacheTTL = resolveRemoteQuotaCacheTTL(card)
    const cacheMatchesIdentity = cacheEntry?.cacheIdentity === cacheIdentity
    const cacheIsFresh = cacheMatchesIdentity && cacheEntry
      ? (now.getTime() - cacheEntry.fetchedAt) < cacheTTL
      : false

    if (cacheEntry && cacheIsFresh && !forceRefresh) {
      return cloneRemoteQuotaItems(cacheEntry.items, now)
    }

    const requestKey = JSON.stringify([tab, ref])
    pendingRemote.set(requestKey, cacheIdentity)
    const queryResult = await resolveProviderQuotaQueryDisplay({
      card,
      now,
      t,
      providerKind: resolveProviderKind?.(tab),
      providerID: ref,
      manual: forceRefresh,
    }).finally(() => pendingRemote.delete(requestKey))
    if (buildRemoteQuotaCacheIdentity(card) !== cacheIdentity) return []
    const fetchedItems = queryResult.items
    const failureMessage = `${queryResult.failureMessage ?? ''}`.trim()
    const failureQueriedAt = Number.isFinite(queryResult.queriedAt)
      ? Number(queryResult.queriedAt)
      : now.getTime()

    const staleItems = fetchedItems.length ? fetchedItems : cacheMatchesIdentity ? cacheEntry?.items : undefined
    if (failureMessage && staleItems?.length && !staleItems.some(item => item.invalidMessage)
      && !isPassiveProviderQuotaQueryType(resolveProviderQuotaQueryType(card.providerQuotaQueryConfig ?? card.providerQuotaQueryType, card.providerQuotaQueryType))) {
      const items = cloneRemoteQuotaItems(staleItems, now).map(item => ({
        ...item,
        refreshErrorMessage: t('components.main.providers.quotaRefreshFailedCached', { reason: failureMessage }),
      }))
      tabCache[ref] = { items, cacheIdentity, fetchedAt: Number.NEGATIVE_INFINITY }
      return cloneRemoteQuotaItems(items, now)
    }

    if (fetchedItems.length > 0) {
      const cachedItems = cloneRemoteQuotaItems(fetchedItems, now)
      tabCache[ref] = {
        items: cachedItems,
        fetchedAt: Math.min(queryResult.queriedAt ?? now.getTime(), now.getTime()),
        cacheIdentity,
      }
      return cloneRemoteQuotaItems(cachedItems, now)
    }

    delete tabCache[ref]
    return failureMessage
      ? buildRemoteQuotaErrorItems({ queriedAt: failureQueriedAt, message: failureMessage })
      : []
  }

  const resolveQuotaForCard = async (
    card: AutomationCard,
    tab: ProviderTab,
    ref: string,
    platform: LogPlatform | '',
    now: Date,
    forceRemoteRefresh: boolean,
  ): Promise<ProviderQuotaDisplayItem[]> => {
    if (hasProviderQuotaQueryType(card.providerQuotaQueryConfig ?? card.providerQuotaQueryType, card.providerQuotaQueryType)) {
      return resolveRemoteQuotaForCard({
        card,
        tab,
        ref,
        now,
        forceRefresh: forceRemoteRefresh,
      })
    }

    return resolveProviderQuotaSnapshot({
      card,
      platform,
      now,
      t,
    })
  }

  const runRefreshProviderQuotas = async (
    forceRemoteRefs: Set<string>,
    autoRefreshRemoteRefs?: Set<string>,
    targetRefs?: Set<string>,
  ) => {
    try {
      const tab = getActiveTab()
      const platform = tabToPlatform(tab)
      const tabCards = cards[tab] ?? []
      const tabQuotaDisplayMap = quotaDisplayMap[tab]
      const tabQuotaRefreshStateMap = quotaRefreshStateMap[tab]
      const tabRemoteQuotaCache = remoteQuotaCacheMap[tab]
      const now = new Date()
      const currentRefs = new Set<string>()
      const isPartialRefresh = targetRefs !== undefined

      const tasks = tabCards.map(async (card, index) => {
        const ref = cardProviderRef(card) || card.name
        if (!ref) return
        currentRefs.add(ref)
        if (tabRemoteQuotaCache[ref] && tabRemoteQuotaCache[ref].cacheIdentity !== buildRemoteQuotaCacheIdentity(card)) {
          delete tabRemoteQuotaCache[ref]
          delete tabQuotaDisplayMap[ref]
        }
        if (targetRefs && !targetRefs.has(ref)) return

        const settings = normalizeBudgetQuotaSettings(card.budgetQuotaSettings)
        const hasQuota = providerBudgetQuotaOrder.some((key) => settings[key].total > 0)
        const hasRemoteQuota = hasProviderQuotaQueryType(
          card.providerQuotaQueryConfig ?? card.providerQuotaQueryType,
          card.providerQuotaQueryType,
        )
        if (!hasQuota && !hasRemoteQuota) {
          // 清理无额度的供应商
          if (tabQuotaDisplayMap[ref]) {
            delete tabQuotaDisplayMap[ref]
          }
          if (tabQuotaRefreshStateMap[ref] !== undefined) {
            delete tabQuotaRefreshStateMap[ref]
          }
          if (tabRemoteQuotaCache[ref]) {
            delete tabRemoteQuotaCache[ref]
          }
          return
        }

        if (!hasRemoteQuota && tabRemoteQuotaCache[ref]) {
          delete tabRemoteQuotaCache[ref]
        }
        if (!hasRemoteQuota && tabQuotaRefreshStateMap[ref] !== undefined) {
          delete tabQuotaRefreshStateMap[ref]
        }

        if (
          hasRemoteQuota
          && !isPassiveProviderQuotaQueryType(resolveProviderQuotaQueryType(card.providerQuotaQueryConfig ?? card.providerQuotaQueryType, card.providerQuotaQueryType))
          && autoRefreshRemoteRefs
          && !forceRemoteRefs.has(ref)
          && !autoRefreshRemoteRefs.has(ref)
        ) {
          if (!tabQuotaDisplayMap[ref] && tabRemoteQuotaCache[ref]?.cacheIdentity === buildRemoteQuotaCacheIdentity(card)) {
            tabQuotaDisplayMap[ref] = cloneRemoteQuotaItems(tabRemoteQuotaCache[ref].items, now)
          }
          tabQuotaRefreshStateMap[ref] = false
          return
        }

        if (hasRemoteQuota) {
          tabQuotaRefreshStateMap[ref] = true
        }

        try {
          const items = await resolveQuotaForCard(
            card,
            tab,
            ref,
            platform,
            now,
            forceRemoteRefs.has(ref),
          )
          const current = cards[tab] ?? []
          if (current === tabCards && (current[index] === card || current.includes(card))) {
            tabQuotaDisplayMap[ref] = items
          } else {
            delete tabQuotaDisplayMap[ref]
            delete tabRemoteQuotaCache[ref]
          }
        } finally {
          if (hasRemoteQuota) {
            tabQuotaRefreshStateMap[ref] = false
          }
        }
      })

      await Promise.all(tasks)

      if (!isPartialRefresh) {
        for (const ref of Object.keys(tabQuotaDisplayMap)) {
          if (!currentRefs.has(ref)) {
            delete tabQuotaDisplayMap[ref]
          }
        }
        for (const ref of Object.keys(tabRemoteQuotaCache)) {
          if (!currentRefs.has(ref)) {
            delete tabRemoteQuotaCache[ref]
          }
        }
        for (const ref of Object.keys(tabQuotaRefreshStateMap)) {
          if (!currentRefs.has(ref)) {
            delete tabQuotaRefreshStateMap[ref]
          }
        }
      }
    } catch (error) {
      console.error('[ProviderQuota] refresh failed:', error)
    }
  }

  const refreshProviderQuotas = (
    options: {
      forceRemoteRefs?: Set<string>
      autoRefreshRemoteRefs?: Set<string>
      targetRefs?: Set<string>
    } = {},
  ) => {
    const tab = getActiveTab()
    const scope = resolveProviderKind?.(tab) || tab
    const hadPendingRefresh = refreshQueued && queuedScope === scope
    if (!hadPendingRefresh) queuedForceRemoteRefs.clear()
    queuedScope = scope
    refreshQueued = true
    options.forceRemoteRefs?.forEach((ref) => {
      const pendingIdentity = pendingRemote.get(JSON.stringify([tab, ref]))
      if (pendingIdentity) {
        const card = cards[tab]?.find(item => (cardProviderRef(item) || item.name) === ref)
        if (card && pendingIdentity === buildRemoteQuotaCacheIdentity(card)) return
      }
      queuedForceRemoteRefs.add(ref)
    })
    const hasAutoRefreshLimit = Object.prototype.hasOwnProperty.call(options, 'autoRefreshRemoteRefs')
    if (!hadPendingRefresh) {
      queuedAutoRefreshRemoteRefs = hasAutoRefreshLimit
        ? new Set(options.autoRefreshRemoteRefs ?? [])
        : null
    } else if (!hasAutoRefreshLimit) {
      queuedAutoRefreshRemoteRefs = null
    } else if (queuedAutoRefreshRemoteRefs !== null) {
      options.autoRefreshRemoteRefs?.forEach((ref) => queuedAutoRefreshRemoteRefs?.add(ref))
    }
    const hasTargetLimit = Object.prototype.hasOwnProperty.call(options, 'targetRefs')
    if (!hadPendingRefresh) {
      queuedTargetRefs = hasTargetLimit
        ? new Set(options.targetRefs ?? [])
        : null
    } else if (!hasTargetLimit) {
      queuedTargetRefs = null
    } else if (queuedTargetRefs !== null) {
      options.targetRefs?.forEach((ref) => queuedTargetRefs?.add(ref))
    }

    if (!refreshTask) {
      refreshTask = (async () => {
        try {
          while (refreshQueued) {
            refreshQueued = false
            const active = getActiveTab()
            if (queuedScope !== (resolveProviderKind?.(active) || active)) continue
            const nextForceRemoteRefs = queuedForceRemoteRefs
            queuedForceRemoteRefs = new Set<string>()
            const nextAutoRefreshRemoteRefs = queuedAutoRefreshRemoteRefs
            queuedAutoRefreshRemoteRefs = null
            const nextTargetRefs = queuedTargetRefs
            queuedTargetRefs = null
            await runRefreshProviderQuotas(
              nextForceRemoteRefs,
              nextAutoRefreshRemoteRefs ?? undefined,
              nextTargetRefs ?? undefined,
            )
          }
        } finally {
          refreshTask = null
        }
      })()
    }

    return refreshTask
  }

  const updateCountdowns = () => {
    const tab = getActiveTab()
    const tabQuotaDisplayMap = quotaDisplayMap[tab]
    let autoRefreshRemoteRefs: Set<string> | undefined
    const now = new Date()
    const previousTickAt = lastCountdownTickAt ?? new Date(now.getTime() - COUNTDOWN_TICK_INTERVAL_MS)
    let needsRefresh = false
    for (const ref in tabQuotaDisplayMap) {
      const items = tabQuotaDisplayMap[ref]
      if (!items) continue
      for (const item of items) {
        if (!item.nextReset) continue
        item.countdownLabel = formatProviderQuotaCountdownLabel(item.nextReset, now)
        // 倒计时刚归零时触发一次数据刷新，使进度条和已用金额及时更新
        if (hasProviderQuotaCountdownCrossedReset(item.nextReset, previousTickAt, now)) {
          if (!needsRefresh) autoRefreshRemoteRefs = resolveAutoRefreshRemoteQuotaRefs?.()
          needsRefresh = true
          const canAutoRefreshRemote = !autoRefreshRemoteRefs || autoRefreshRemoteRefs.has(ref)
          if (canAutoRefreshRemote) {
            // 到期触发的是自动刷新，不能绕过全局仅手动查询。
            const cached = remoteQuotaCacheMap[tab][ref]
            if (cached && Number.isFinite(cached.fetchedAt)) cached.fetchedAt = Number.NEGATIVE_INFINITY
          }
        }
      }
    }
    lastCountdownTickAt = now
    if (needsRefresh) {
      void refreshProviderQuotas({
        ...(autoRefreshRemoteRefs ? { autoRefreshRemoteRefs } : {}),
      })
    }
  }

  const getQuotaDisplay = (card: AutomationCard): ProviderQuotaDisplayItem[] => {
    const ref = cardProviderRef(card) || card.name
    return quotaDisplayMap[getActiveTab()][ref] ?? []
  }

  const isQuotaRefreshing = (card: AutomationCard) => {
    const ref = cardProviderRef(card) || card.name
    return quotaRefreshStateMap[getActiveTab()][ref] === true
  }

  const startTimers = () => {
    stopTimers()
    lastCountdownTickAt = new Date()
    refreshTimer = globalThis.setInterval(() => {
      const autoRefreshRemoteRefs = resolveAutoRefreshRemoteQuotaRefs?.()
      void refreshProviderQuotas(
        autoRefreshRemoteRefs
          ? { autoRefreshRemoteRefs }
          : undefined,
      )
    }, QUOTA_REFRESH_INTERVAL_MS)
    countdownTimer = globalThis.setInterval(updateCountdowns, COUNTDOWN_TICK_INTERVAL_MS)
  }

  const stopTimers = () => {
    if (refreshTimer !== undefined) {
      globalThis.clearInterval(refreshTimer)
      refreshTimer = undefined
    }
    if (countdownTimer !== undefined) {
      globalThis.clearInterval(countdownTimer)
      countdownTimer = undefined
    }
    lastCountdownTickAt = null
  }

  onUnmounted(stopTimers)

  return {
    quotaDisplayMap,
    quotaRefreshStateMap,
    refreshProviderQuotas,
    getQuotaDisplay,
    isQuotaRefreshing,
    startTimers,
    stopTimers,
  }
}
