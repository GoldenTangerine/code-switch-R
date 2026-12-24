/**
 * @name: 供应商页面类型
 * @Descripttion: 定义供应商编辑与列表状态。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-10-24 23:20:14
 * @LastEditTime: 2026-10-24 23:20:14
 * @FilePath: frontend/src/components/Main/types.ts
 */
import type { AutomationCard, ClaudeDesktopModelRoute, ModelMappingMissPolicy, ProviderToolCompatibility } from '../../data/cards'
import type { BlacklistStatus } from '../../services/blacklist'
import type { ConfigFile, ProxyInjection } from '../../services/customCliService'
import type { BudgetQuotaAdjustments, BudgetQuotaKey, BudgetQuotaSettings } from '../../utils/budgetUsage'
import type { ProviderQuotaQueryConfig, ProviderQuotaQueryType } from '../../utils/providerQuotaQuery'

export type TranslateFn = (key: string, ...args: any[]) => string

export type ProviderTab = 'claude' | 'codex' | 'gemini' | 'opencode' | 'grokbuild' | 'claude-desktop' | 'openclaw' | 'hermes' | 'pi' | 'others'

export type MainTabOption = {
  id: ProviderTab
  label: string
  icon: string
}

export interface MainTabStatus {
  proxyEnabled: boolean
  concurrencyLimited: boolean
  proxySupported: boolean
}

export type ResolvedTheme = 'light' | 'dark'

export type ProviderDragTargetPosition = 'before' | 'after'

export type ProviderDragTarget = {
  id: number
  position: ProviderDragTargetPosition
}

export type ProviderDragEndPayload = {
  dropEffect: DataTransfer['dropEffect'] | 'none'
  clientX: number | null
  clientY: number | null
  endedInsideList?: boolean | null
}

export interface LastUsedProvider {
  platform: string
  source_platform?: string
  tool_id?: string
  provider_id?: string
  provider_name: string
  updated_at: number
}

export type VendorForm = {
  providerRef?: string
  name: string
  apiUrl: string
  apiKey: string
  officialSite: string
  apiKeyUrl?: string
  icon: string
  enabled: boolean
  quotaAutoDisabled?: boolean
  quotaAutoDisablePaused?: boolean
  hideLogBadge?: boolean
  apiFormat?: 'anthropic' | 'openai_chat' | 'openai_responses'
  anthropicCacheTTL?: '' | '5m' | '1h'
  supportedModels?: Record<string, boolean>
  modelMapping?: Record<string, string>
  modelMappingDisabled?: Record<string, boolean>
  modelMappingReasoningEfforts?: Record<string, string>
  modelMappingSupports1M?: Record<string, boolean>
  modelMappingMissPolicy?: ModelMappingMissPolicy
  modelPassthroughPatterns?: string[]
  requestBodyOverrides?: Record<string, any>
  toolCompatibility?: ProviderToolCompatibility
  level?: number
  providerConcurrencyLimit?: number
  sessionMaxSessions?: number
  sessionTTLMinutes?: number
  apiEndpoint?: string
  opencodeNpm?: string
  opencodeSettingsConfig?: Record<string, any>
  // Grok Build：~/.grok/config.toml 的完整 TOML 片段（[model.<profile>] 表）
  configTOML?: string
  // Claude Desktop：接入模式（direct 直连官方/第三方 API，proxy 走本地 :18100 代理）
  claudeDesktopMode?: string
  // Claude Desktop：模型路由列表（name 必填、labelOverride 可选、supports1m 声明 1M 上下文）
  claudeDesktopModelRoutes?: ClaudeDesktopModelRoute[]
  category?: string
  authProvider?: string
  authAccountId?: string
  partnerPromotionKey?: string
  liveConfigManaged?: boolean
  isInConfig?: boolean
  cliConfig?: Record<string, any>
  cliConfigPersistValue?: Record<string, any>
  cliConfigShouldPersist?: boolean
  availabilityMonitorEnabled?: boolean
  connectivityAutoBlacklist?: boolean
  availabilityConfig?: {
    testModel?: string
    testEndpoint?: string
    timeout?: number
  }
  connectivityCheck?: boolean
  connectivityTestModel?: string
  connectivityTestEndpoint?: string
  connectivityAuthType?: string
  budgetQuotaSettings?: BudgetQuotaSettings
  budgetQuotaUsedAdjustments?: BudgetQuotaAdjustments
  providerQuotaQueryType?: ProviderQuotaQueryType
  providerQuotaQueryConfig?: ProviderQuotaQueryConfig
}

export type ProviderQuotaDisplayItem = {
  key: string
  label: string
  used: number
  total: number
  unlimited?: boolean
  progressRatio: number
  countdownLabel: string
  nextReset: Date | null
  periodStart?: string
  resetISO?: string
  isWallet?: boolean
  queriedAt?: number
  valueMode?: 'currency' | 'count'
  unit?: string
  extra?: string
  invalidMessage?: string
  refreshErrorMessage?: string
  /** 被动采样推算标记：aged / projected / reset，空表示最新读数 */
  estimate?: string
  /** 被动采样时间（毫秒），仅被动采样项携带，比 queriedAt 更接近数据实际获取时间 */
  sampledAt?: number
}

export type ProviderStatDisplay =
  | {
      state: 'loading' | 'empty'
      message: string
      unreadFailedRequests: number
      hasUnreadErrorLogs: boolean
    }
  | {
      state: 'ready'
      requests: string
      tokens: string
      costLabel: string
      costParts: ProviderCostDisplayPart[]
      costFormatted: string
      costValue: number
      ttft: string
      tps: string
      performanceHint: string
      successRateLabel: string
      successRateClass: string
      successRateHint: string
      failedRequests: number
      unreadFailedRequests: number
      hasUnreadErrorLogs: boolean
    }

export type ProviderCostDisplayPart = {
  type: 'currency' | 'amount'
  value: string
}

export interface ProviderBlacklistCounters {
  failureCount: number
  failureThreshold: number | null
  healthFailureCount: number
  healthFailureThreshold: number | null
}

export type ProviderCardViewModel = {
  card: AutomationCard
  dragging: boolean
  dragOver: boolean
  isLastUsed: boolean
  isDefaultHostedProvider: boolean
  isHighlighted: boolean
  isDirectApplied: boolean
  blacklistStatus: BlacklistStatus | null
  blacklistCounters: ProviderBlacklistCounters
  connectivityClass: string
  connectivityTooltip: string
  stats: ProviderStatDisplay
  concurrencyStatus?: ProviderConcurrencyStatusView
  concurrencyLimitEnabled: boolean
  quotaDisplay: ProviderQuotaDisplayItem[]
  quotaRefreshing: boolean
  formattedOfficialSite: string
  iconSvg: string
  vendorInitials: string
}

export type ProviderConcurrencyStatusView = {
  platform: string
  providerId: string
  providerName: string
  activeRequests: number
  limit?: number
  requests?: ProviderConcurrencyRequestView[]
}

export type ProviderSessionSwitchCandidateView = {
  providerId: string
  providerName: string
  level: number
  current: boolean
  available: boolean
  switchable: boolean
  boundSessions: number
  activeRequests: number
  maxSessions: number
  ttlMinutes: number
  loadRate: number
  requestedModel?: string
  modelCompatible: boolean
  reason?: string
}

export type ProviderConcurrencyRequestView = {
  id: string
  platform: string
  providerId: string
  providerName: string
  userAgent?: string
  requestedModel?: string
  model?: string
  mappedModel?: string
  modelMappingPattern?: string
  modelMappingTarget?: string
  modelOverride?: string
  modelRouteCaptured?: boolean
  sessionPreferredProviderId?: string
  sessionPreferredProvider?: string
  sessionProviderRoute?: 'preferred' | 'fallback' | ''
  sessionIdentitySource?: 'cursor_conversation' | 'codex_explicit' | 'prompt_cache_key' | string
  sessionNumber?: number
  rootSessionNumber?: number
  parentSessionNumber?: number
  sessionRole?: string
  sessionSwitchable?: boolean
  sessionManualOverride?: boolean
  parameters?: ProviderConcurrencyRequestParameterView[]
  endpoint?: string
  isStream?: boolean
  startedAt: number
  durationMs: number
}

export type ProviderConcurrencyRequestParameterView = {
  key: 'reasoning_effort' | 'max_output_tokens'
  requestedValue?: string
  actualValue?: string
  source?: 'request' | 'request_body_override' | 'model_mapping' | ''
}


export type CustomCliToolDraft = {
  name: string
  configFiles: ConfigFile[]
  proxyInjection: ProxyInjection[]
}
