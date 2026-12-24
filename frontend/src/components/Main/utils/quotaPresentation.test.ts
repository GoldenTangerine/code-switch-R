/**
 * @name: 额度展示回归测试
 * @Descripttion: 覆盖消耗速度、计费日期、展示方向与余额识别。
 * @version: 1.0.0
 * @Author: sm
 * @Date: 2026-12-24 10:49:12
 * @LastEditTime: 2026-12-24 10:49:12
 * @FilePath: frontend/src/components/Main/utils/quotaPresentation.test.ts
 */
// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from 'vitest'
import { isProviderQuotaBalanceItem } from './providerQuotaCardDisplay'
import {
  loadQuotaPresentation, presentQuota, quotaDisplay, quotaPace, quotaPaceEnabled, setQuotaDisplay, setQuotaPace,
} from './quotaPresentation'

const hour = 3_600_000
const at = Date.parse('2026-09-08T12:00:00Z')
const base = { key: 'five_hour', nextReset: new Date(at + 3 * hour), total: 100, progressRatio: 0.5 }

describe('provider quota presentation', () => {
  afterEach(() => {
    localStorage.removeItem('app-settings-quotaDisplay')
    localStorage.removeItem('app-settings-quotaPace')
    loadQuotaPresentation()
  })

  it.each([[37, 'behind'], [38, 'normal'], [42, 'normal'], [43, 'ahead'], [59, 'ahead'], [60, 'fast']] as const)(
    'classifies %d%% used after 40%% of the window as %s',
    (usage, status) => {
      const pace = quotaPace({ ...base, progressRatio: usage / 100 }, at, 'used')
      expect(pace).toMatchObject({ elapsed: 40, marker: 40, status })
    },
  )

  it('freezes the elapsed time at the sample instant, but expires on the real clock', () => {
    const item = { ...base, queriedAt: at + hour, sampledAt: at }
    const pace = quotaPace(item, at + 2 * hour, 'remaining')
    expect(pace).toMatchObject({ marker: 60, status: 'ahead', runsOutAt: at + 2 * hour })
    expect(quotaPace(item, at + 3 * hour, 'remaining')).toBeUndefined()
    expect(quotaPace({ ...item, estimate: 'projected' }, at, 'used')).toBeUndefined()
  })

  it('prefers actual periods, rejects ambiguous short months and preserves the offset date', () => {
    const end = '2027-02-28T00:00:00+08:00'
    const item = { ...base, key: 'monthly', nextReset: new Date(end), resetISO: end }
    const now = Date.parse(end) - 14 * 24 * hour
    expect(quotaPace(item, now, 'used')).toBeUndefined()
    expect(quotaPace({ ...item, periodStart: '2027-01-31T00:00:00+08:00' }, now, 'used')?.marker).toBe(50)
    expect(quotaPace({ ...item, periodStart: end }, now, 'used')).toBeUndefined()
    expect(quotaPace({ ...item, periodStart: 'bad date' }, now, 'used')).toBeUndefined()
  })

  it('hides unknown, exhausted and out-of-period markers', () => {
    expect(quotaPace({ ...base, key: 'custom' }, at, 'used')).toBeUndefined()
    expect(quotaPace({ ...base, progressRatio: 0.996 }, at, 'used')).toBeUndefined()
    expect(quotaPace({ ...base, nextReset: new Date(at + 6 * hour) }, at, 'used')).toBeUndefined()
    expect(quotaPace({ ...base, nextReset: null, progressRatio: 0 }, at, 'used')).toEqual({ elapsed: 0, status: 'behind' })
  })

  it('restores preferences and reverses both bar and marker without changing pace', () => {
    const item = { ...base, progressRatio: 0.75 }
    expect(presentQuota(item, at)).toMatchObject({ width: 75, text: '75%', pace: { status: 'fast', marker: 40 } })
    setQuotaDisplay('remaining')
    quotaDisplay.value = 'used'
    loadQuotaPresentation()
    expect(presentQuota(item, at)).toMatchObject({ width: 25, text: '25%', pace: { status: 'fast', marker: 60 } })
    setQuotaPace(false)
    quotaPaceEnabled.value = true
    loadQuotaPresentation()
    expect(presentQuota(item, at).pace).toBeUndefined()
  })

  it('keeps official wallets, unlimited keys and unused capped keys distinct', () => {
    const item = { key: 'balance', valueMode: 'currency', queriedAt: at, total: 100, used: 20, nextReset: null } as const
    expect(isProviderQuotaBalanceItem({ ...item, isWallet: true })).toBe(true)
    expect(isProviderQuotaBalanceItem({ ...item, key: 'key_limit', total: 0, unlimited: true })).toBe(true)
    expect(isProviderQuotaBalanceItem({ ...item, key: 'key_limit', used: 0 })).toBe(false)
    expect(isProviderQuotaBalanceItem({ ...item, key: 'weekly', used: 0 })).toBe(false)
  })
})
