<template>
  <section
    class="mt-3 rounded-lg border border-primary-200 bg-primary-50/50 p-3 dark:border-primary-900/40 dark:bg-primary-900/10"
    data-testid="idle-time-pricing"
  >
    <div class="flex flex-wrap items-start justify-between gap-2">
      <div>
        <label class="block text-xs font-medium text-gray-600 dark:text-gray-300">
          {{ t('admin.channels.form.idleTimePricing') }}
        </label>
        <p class="mt-0.5 text-xs text-gray-400">
          {{ t('admin.channels.form.idleTimePricingHint') }}
        </p>
      </div>
    </div>

    <div class="mt-2 grid grid-cols-1 gap-2 sm:grid-cols-2">
      <div class="min-w-0">
        <label class="block text-xs text-gray-400">
          {{ t('admin.channels.form.timezone') }}
        </label>
        <Select
          :model-value="modelValue.timezone"
          :options="timezoneOptions"
          :aria-label="t('admin.channels.form.timezone')"
          data-testid="idle-pricing-timezone"
          searchable
          creatable
          class="mt-1 w-full"
          @update:model-value="updateTimezone"
        />
      </div>
      <div class="min-w-0">
        <label class="block text-xs text-gray-400">
          {{ t('admin.channels.form.timePricingDayScope') }}
        </label>
        <Select
          :model-value="modelValue.weekdays_only"
          :options="dayScopeOptions"
          :aria-label="t('admin.channels.form.timePricingDayScope')"
          data-testid="idle-pricing-day-scope"
          class="mt-1 w-full"
          @update:model-value="updateDayScope"
        />
      </div>
    </div>

    <div v-if="modelValue.periods.length > 0" class="mt-2 space-y-2">
      <div
        v-for="(period, index) in modelValue.periods"
        :key="index"
        class="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_2rem] sm:items-end"
      >
        <div class="min-w-0">
          <label :for="`${inputIdPrefix}-start-${index}`" class="block text-xs text-gray-400">
            {{ t('admin.channels.form.startTime') }}
          </label>
          <input
            :id="`${inputIdPrefix}-start-${index}`"
            :value="period.start_time"
            type="text"
            inputmode="numeric"
            maxlength="8"
            placeholder="HH:mm:ss"
            pattern="[0-9]{2}:[0-9]{2}:[0-9]{2}"
            autocomplete="off"
            class="input mt-1 w-full text-sm"
            @input="updatePeriod(index, 'start_time', normalizeClockTime(($event.target as HTMLInputElement).value))"
          />
        </div>
        <div class="min-w-0">
          <label :for="`${inputIdPrefix}-end-${index}`" class="block text-xs text-gray-400">
            {{ t('admin.channels.form.endTime') }}
          </label>
          <input
            :id="`${inputIdPrefix}-end-${index}`"
            :value="period.end_time"
            type="text"
            inputmode="numeric"
            maxlength="8"
            placeholder="HH:mm:ss"
            pattern="[0-9]{2}:[0-9]{2}:[0-9]{2}"
            autocomplete="off"
            class="input mt-1 w-full text-sm"
            @input="updatePeriod(index, 'end_time', normalizeClockTime(($event.target as HTMLInputElement).value))"
          />
        </div>
        <button
          type="button"
          class="flex h-8 w-8 items-center justify-center rounded text-gray-400 hover:text-red-500"
          :title="t('admin.channels.form.removeIdleTime')"
          :aria-label="t('admin.channels.form.removeIdleTime')"
          :data-testid="`remove-idle-period-${index}`"
          @click="removePeriod(index)"
        >
          <Icon name="trash" size="sm" />
        </button>
      </div>
    </div>
  </section>
</template>

<script setup lang="ts">
import { computed, getCurrentInstance } from 'vue'
import { useI18n } from 'vue-i18n'
import Select from '@/components/common/Select.vue'
import Icon from '@/components/icons/Icon.vue'
import {
  COMMON_TIMEZONES,
  formatTimezoneOffset,
  type TimePricingFormEntry,
  type TimePricingPeriodFormEntry,
} from './types'

/**
 * 空闲时段配置（分组卡专用）。
 *
 * 与渠道卡的 TimePricingSection 区别：这里**不暴露每段倍率** —— 空闲倍率是卡片级单值，
 * 在销售倍率旁边填写（见 PricingEntryCard），时段行只描述时间窗。落库时两者合成
 * `time_pricing.periods[].multiplier`，见 applyIdleMultiplierToPeriods。
 */
const { t } = useI18n()

const props = defineProps<{ modelValue: TimePricingFormEntry }>()
const emit = defineEmits<{ 'update:modelValue': [value: TimePricingFormEntry] }>()
const inputIdPrefix = `idle-pricing-${getCurrentInstance()?.uid}`

const timezoneOptions = COMMON_TIMEZONES.map(value => {
  const offset = formatTimezoneOffset(value)
  return { value, label: offset ? `${value} (${offset})` : value }
})

const dayScopeOptions = computed(() => [
  { value: false, label: t('admin.channels.form.timePricingEveryDay') },
  { value: true, label: t('admin.channels.form.timePricingWeekdaysOnly') },
])

function updateTimezone(value: string | number | boolean | null) {
  emit('update:modelValue', { ...props.modelValue, timezone: String(value ?? '') })
}

function updateDayScope(value: string | number | boolean | null) {
  emit('update:modelValue', { ...props.modelValue, weekdays_only: value === true })
}

function normalizeClockTime(value: string): string {
  const normalized = value.replace(/：/g, ':')
  return normalized === '24:00:00' ? '00:00:00' : normalized
}

function updatePeriod(index: number, field: keyof TimePricingPeriodFormEntry, value: string) {
  const periods = props.modelValue.periods.map((period, current) =>
    current === index ? { ...period, [field]: value } : period)
  emit('update:modelValue', { ...props.modelValue, periods })
}

function removePeriod(index: number) {
  emit('update:modelValue', {
    ...props.modelValue,
    periods: props.modelValue.periods.filter((_period, current) => current !== index),
  })
}
</script>
