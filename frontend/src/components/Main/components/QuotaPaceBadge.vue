<!--
@name: 额度消耗速度标签
@Descripttion: 在卡片与托盘中显示套餐消耗速度和预计耗尽时间。
@version: 1.0.0
@Author: sm
@Date: 2026-12-24 10:45:44
@LastEditTime: 2026-12-24 10:45:44
@FilePath: frontend/src/components/Main/components/QuotaPaceBadge.vue
-->
<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QuotaPace } from '../utils/quotaPresentation'
import { formatProviderQuotaCountdown } from '../utils/providerQuotaSnapshot'

const props = defineProps<{ pace: QuotaPace; now: number }>()
const { t } = useI18n()
const hint = computed(() => {
  if (props.pace.marker === undefined) return t('quotaPresentation.notStarted')
  const remainingMs = (props.pace.runsOutAt ?? 0) - props.now
  const elapsed = t('quotaPresentation.elapsed', { amount: props.pace.elapsed })
  return remainingMs >= 60_000
    ? elapsed + ' · ' + t('quotaPresentation.runsOut', { time: formatProviderQuotaCountdown(remainingMs) })
    : elapsed
})
</script>

<template>
  <span class="quota-pace" :data-pace="pace.status" :title="hint">
    {{ t(`quotaPresentation.${pace.status}`) }}
  </span>
</template>

<style>
.quota-pace {
  display: inline-flex;
  flex: none;
  padding: 1px 4px;
  font-size: 10px;
  font-weight: 600;
  line-height: 14px;
  white-space: nowrap;
  border-radius: 4px;
  color: #047857;
  background: color-mix(in srgb, currentColor 10%, transparent);
}
.quota-pace[data-pace="ahead"] { color: #a35400; }
.quota-pace[data-pace="fast"] { color: #c32727; }
:is(.dark, .theme-dark) .quota-pace { color: #6ee7b7; }
:is(.dark, .theme-dark) .quota-pace[data-pace="ahead"] { color: #fcd34d; }
:is(.dark, .theme-dark) .quota-pace[data-pace="fast"] { color: #fda4af; }
.quota-pace-marker {
  position: absolute;
  inset-block: 0;
  width: 2px;
  transform: translateX(-50%);
  background: #172033;
  box-shadow: 0 0 0 1px #ffffffda;
  pointer-events: none;
}
</style>
