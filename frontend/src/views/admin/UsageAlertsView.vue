<template>
  <AppLayout>
    <div class="space-y-3">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 class="text-lg font-semibold text-gray-900 dark:text-white">用量告警</h1>
          <p class="mt-1 max-w-2xl text-sm text-gray-500 dark:text-gray-400">
            按滑动窗口统计消费金额，超过阈值自动发邮件。建议同时开启 3 小时、8 小时、24 小时三层规则：
            短窗口抢时间，长窗口兜总量。
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button class="btn btn-secondary" :disabled="busy" @click="handleApplyPresets">
            一键套用推荐规则
          </button>
          <button class="btn btn-secondary" :disabled="busy" @click="handleCheck">
            立即检查
          </button>
          <button class="btn btn-primary" :disabled="busy" @click="openCreate">
            新建规则
          </button>
        </div>
      </div>

      <div
        v-if="notice"
        class="rounded-xl border px-3 py-2 text-sm"
        :class="
          noticeType === 'error'
            ? 'border-red-200 bg-red-50 text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300'
            : 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-900 dark:bg-emerald-950/40 dark:text-emerald-300'
        "
      >
        {{ notice }}
      </div>

      <!-- 默认收件人 -->
      <div class="rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-700 dark:bg-dark-800">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 class="text-[13px] font-semibold text-gray-900 dark:text-white">默认收件人</h2>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              规则未单独填写收件人时使用这里的地址。可填多个，用逗号或换行分隔。
            </p>
          </div>
          <button class="btn btn-secondary btn-sm" :disabled="busy" @click="handleSaveDefaults">
            保存
          </button>
        </div>
        <textarea
          v-model="defaultRecipientsText"
          rows="2"
          class="input mt-3 w-full font-mono text-sm"
          placeholder="ops@example.com, boss@example.com"
        />
        <div class="mt-2 flex flex-wrap items-center gap-2">
          <button class="btn btn-ghost btn-sm" :disabled="busy" @click="handleSendTest">
            发送测试邮件
          </button>
          <span class="text-xs text-gray-400 dark:text-gray-500">
            需要先在「系统设置 → 邮件」里配好 SMTP，否则邮件发不出去。
          </span>
        </div>
      </div>

      <!-- 规则列表 -->
      <div class="rounded-xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800">
        <div class="flex items-center justify-between border-b border-gray-200 px-3 py-2 dark:border-dark-700">
          <h2 class="text-[13px] font-semibold text-gray-900 dark:text-white">
            告警规则
            <span class="ml-1 text-xs font-normal text-gray-400">共 {{ rules.length }} 条</span>
          </h2>
          <button class="text-xs text-primary-600 hover:underline dark:text-primary-400" :disabled="busy" @click="loadAll">
            刷新
          </button>
        </div>

        <div v-if="!rules.length" class="px-3 py-10 text-center text-sm text-gray-500 dark:text-gray-400">
          还没有规则。点「一键套用推荐规则」可以按当前量级生成 9 条起点配置，再按需微调。
        </div>

        <div v-else class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead>
              <tr class="text-left text-xs uppercase tracking-wider text-gray-500 dark:text-gray-400">
                <th class="px-3 py-2 font-medium">规则</th>
                <th class="px-3 py-2 font-medium">维度</th>
                <th class="px-3 py-2 font-medium">窗口</th>
                <th class="px-3 py-2 font-medium">绝对阈值</th>
                <th class="px-3 py-2 font-medium">基线</th>
                <th class="px-3 py-2 font-medium">冷却</th>
                <th class="px-3 py-2 font-medium">收件人</th>
                <th class="px-3 py-2 font-medium">状态</th>
                <th class="px-3 py-2 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700/60">
              <tr v-for="rule in sortedRules" :key="rule.id" class="align-top">
                <td class="px-3 py-2">
                  <div class="font-medium text-gray-900 dark:text-white">{{ rule.name }}</div>
                  <div v-if="rule.last_triggered_at" class="mt-0.5 text-xs text-gray-400">
                    上次触发 {{ formatTime(rule.last_triggered_at) }}
                  </div>
                </td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">{{ scopeLabel(rule.scope_type) }}</td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">{{ windowLabel(rule.window_minutes) }}</td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">{{ money(rule.threshold_amount) }}</td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">
                  <span v-if="rule.baseline_enabled">
                    {{ rule.baseline_multiplier }}× / 下限 {{ money(rule.baseline_floor_amount) }}
                  </span>
                  <span v-else class="text-gray-400">关闭</span>
                </td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">{{ rule.cooldown_minutes }} 分钟</td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">
                  <span v-if="rule.recipients.length">{{ rule.recipients.length }} 个</span>
                  <span v-else class="text-gray-400">用默认</span>
                </td>
                <td class="px-3 py-2">
                  <button
                    class="inline-flex items-center rounded-full px-2 py-0.5 text-xs font-medium"
                    :class="
                      rule.enabled
                        ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
                        : 'bg-gray-100 text-gray-500 dark:bg-dark-700 dark:text-gray-400'
                    "
                    :disabled="busy"
                    @click="toggleRule(rule)"
                  >
                    {{ rule.enabled ? '启用' : '停用' }}
                  </button>
                  <span
                    v-if="rule.auto_disable_key"
                    class="ml-1 inline-flex items-center rounded-full bg-amber-100 px-2 py-0.5 text-xs text-amber-700 dark:bg-amber-950 dark:text-amber-300"
                  >
                    自动禁用
                  </span>
                </td>
                <td class="px-3 py-2 text-right text-xs whitespace-nowrap">
                  <button class="text-primary-600 hover:underline dark:text-primary-400" @click="openEdit(rule)">
                    编辑
                  </button>
                  <button class="ml-3 text-red-600 hover:underline dark:text-red-400" @click="handleDelete(rule)">
                    删除
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 试算 -->
      <div class="rounded-xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800">
        <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 px-3 py-2 dark:border-dark-700">
          <div>
            <h2 class="text-[13px] font-semibold text-gray-900 dark:text-white">当前窗口试算</h2>
            <p class="mt-1 text-xs text-gray-500 dark:text-gray-400">
              用真实数据算一遍，只展示不动手：不写事件、不发邮件，用来确认阈值定得松紧是否合适。
            </p>
          </div>
          <button class="btn btn-secondary btn-sm" :disabled="busy" @click="loadPreview">重新试算</button>
        </div>
        <div v-if="!preview.length" class="px-3 py-8 text-center text-sm text-gray-500 dark:text-gray-400">
          暂无可试算数据（窗口内没有消费记录，或还没有启用中的规则）。
        </div>
        <div v-else class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead>
              <tr class="text-left text-xs uppercase tracking-wider text-gray-500 dark:text-gray-400">
                <th class="px-3 py-2 font-medium">规则</th>
                <th class="px-3 py-2 font-medium">对象</th>
                <th class="px-3 py-2 font-medium">窗口金额</th>
                <th class="px-3 py-2 font-medium">绝对阈值</th>
                <th class="px-3 py-2 font-medium">历史基线</th>
                <th class="px-3 py-2 font-medium">倍数</th>
                <th class="px-3 py-2 font-medium">判定</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700/60">
              <tr v-for="(item, index) in preview" :key="`${item.rule_id}-${item.scope_label}-${index}`">
                <td class="px-3 py-2 text-xs text-gray-700 dark:text-gray-200">{{ item.rule_name }}</td>
                <td class="max-w-xs truncate px-3 py-2 text-xs text-gray-600 dark:text-gray-300" :title="item.scope_label">
                  {{ item.scope_label }}
                </td>
                <td class="px-3 py-2 text-xs font-medium text-gray-900 dark:text-white">{{ money(item.amount) }}</td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">{{ money(item.threshold_amount) }}</td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">
                  {{ item.baseline_amount != null ? money(item.baseline_amount) : '—' }}
                </td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">
                  {{ item.baseline_multiple != null ? item.baseline_multiple.toFixed(1) + '×' : '—' }}
                </td>
                <td class="px-3 py-2 text-xs">
                  <span v-if="item.would_trigger" class="font-medium text-red-600 dark:text-red-400">会触发</span>
                  <span v-else class="text-gray-400">未超阈值</span>
                  <span v-if="item.in_cooldown" class="ml-1 text-xs text-amber-600 dark:text-amber-400">冷却中</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <!-- 事件历史 -->
      <div class="rounded-xl border border-gray-200 bg-white dark:border-dark-700 dark:bg-dark-800">
        <div class="flex items-center justify-between border-b border-gray-200 px-3 py-2 dark:border-dark-700">
          <h2 class="text-[13px] font-semibold text-gray-900 dark:text-white">
            触发历史
            <span class="ml-1 text-xs font-normal text-gray-400">共 {{ eventTotal }} 条</span>
          </h2>
          <button class="text-xs text-primary-600 hover:underline dark:text-primary-400" :disabled="busy" @click="loadEvents">
            刷新
          </button>
        </div>
        <div v-if="!events.length" class="px-3 py-8 text-center text-sm text-gray-500 dark:text-gray-400">
          还没有触发记录。
        </div>
        <div v-else class="overflow-x-auto">
          <table class="min-w-full divide-y divide-gray-200 dark:divide-dark-700">
            <thead>
              <tr class="text-left text-xs uppercase tracking-wider text-gray-500 dark:text-gray-400">
                <th class="px-3 py-2 font-medium">触发时间</th>
                <th class="px-3 py-2 font-medium">规则</th>
                <th class="px-3 py-2 font-medium">对象</th>
                <th class="px-3 py-2 font-medium">金额</th>
                <th class="px-3 py-2 font-medium">原因</th>
                <th class="px-3 py-2 font-medium">邮件</th>
                <th class="px-3 py-2 font-medium">处置</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700/60">
              <tr v-for="event in events" :key="event.id">
                <td class="px-3 py-2 text-xs whitespace-nowrap text-gray-600 dark:text-gray-300">
                  {{ formatTime(event.fired_at) }}
                </td>
                <td class="px-3 py-2 text-xs text-gray-700 dark:text-gray-200">{{ event.rule_name }}</td>
                <td class="max-w-xs truncate px-3 py-2 text-xs text-gray-600 dark:text-gray-300" :title="event.scope_label">
                  {{ event.scope_label }}
                </td>
                <td class="px-3 py-2 text-xs font-medium text-gray-900 dark:text-white">{{ money(event.amount) }}</td>
                <td class="px-3 py-2 text-xs text-gray-600 dark:text-gray-300">{{ reasonLabel(event.trigger_reason) }}</td>
                <td class="px-3 py-2 text-xs">
                  <span v-if="event.email_sent" class="text-emerald-600 dark:text-emerald-400">已发送</span>
                  <span v-else class="text-gray-400" :title="event.email_error">{{ event.email_error || '未发送' }}</span>
                </td>
                <td class="px-3 py-2 text-xs">
                  <span v-if="event.action_taken === 'key_disabled'" class="text-amber-600 dark:text-amber-400">已禁用 Key</span>
                  <span v-else class="text-gray-400">仅告警</span>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>
    </div>

    <BaseDialog :show="dialogOpen" :title="editingId ? '编辑告警规则' : '新建告警规则'" width="wide" @close="dialogOpen = false">
      <div class="space-y-3">
        <div>
          <label class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">规则名称</label>
          <input v-model="form.name" class="input w-full" placeholder="例如：单Key-3小时" />
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">统计维度</label>
            <select v-model="form.scope_type" class="input w-full">
              <option value="api_key">单个 API Key（最灵敏，推荐）</option>
              <option value="user">单个用户（合计该用户全部 Key）</option>
              <option value="global">全站合计</option>
            </select>
            <p class="mt-1 text-xs text-gray-400">每种维度都会对范围内每个对象分别判定，不是只算一次总和。</p>
          </div>
          <div>
            <label class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">时间窗口</label>
            <div class="flex flex-wrap items-center gap-2">
              <button
                v-for="preset in windowPresets"
                :key="preset.value"
                class="rounded-lg border px-2.5 py-1 text-xs"
                :class="
                  form.window_minutes === preset.value
                    ? 'border-primary-500 bg-primary-50 text-primary-700 dark:bg-primary-950 dark:text-primary-300'
                    : 'border-gray-200 text-gray-600 dark:border-dark-600 dark:text-gray-300'
                "
                @click="form.window_minutes = preset.value"
              >
                {{ preset.label }}
              </button>
              <input
                v-model.number="form.window_minutes"
                type="number"
                min="5"
                class="input w-24"
                placeholder="分钟"
              />
              <span class="text-xs text-gray-400">分钟</span>
            </div>
          </div>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
              绝对阈值（元）
            </label>
            <input v-model.number="form.threshold_amount" type="number" min="0" step="0.01" class="input w-full" />
            <p class="mt-1 text-xs text-gray-400">窗口内消费达到该金额即触发。填 0 表示只用基线判定。</p>
          </div>
          <div>
            <label class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">冷却时间（分钟）</label>
            <input v-model.number="form.cooldown_minutes" type="number" min="1" class="input w-full" />
            <p class="mt-1 text-xs text-gray-400">触发后这段时间内不再重复提醒，避免持续超阈值时刷屏。</p>
          </div>
        </div>

        <div class="rounded-lg border border-gray-200 p-4 dark:border-dark-600">
          <label class="flex items-center gap-2 text-sm font-medium text-gray-700 dark:text-gray-300">
            <input v-model="form.baseline_enabled" type="checkbox" />
            启用相对基线判定（推荐）
          </label>
          <p class="mt-1 text-xs text-gray-400">
            当前窗口金额超过「自身过去若干天同时段均值 × 倍数」时也触发。自动适配每个账号的规模，
            大客户不会被误报，小客户被刷能立刻发现。
          </p>
          <div v-if="form.baseline_enabled" class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div>
              <label class="mb-1 block text-xs text-gray-500 dark:text-gray-400">倍数</label>
              <input v-model.number="form.baseline_multiplier" type="number" min="1" step="0.5" class="input w-full" />
            </div>
            <div>
              <label class="mb-1 block text-xs text-gray-500 dark:text-gray-400">金额下限（元）</label>
              <input v-model.number="form.baseline_floor_amount" type="number" min="0" step="0.5" class="input w-full" />
            </div>
            <div>
              <label class="mb-1 block text-xs text-gray-500 dark:text-gray-400">参照天数</label>
              <input v-model.number="form.baseline_days" type="number" min="1" max="60" class="input w-full" />
            </div>
          </div>
        </div>

        <div>
          <label class="mb-1 block text-sm font-medium text-gray-700 dark:text-gray-300">
            收件人（留空则用全局默认）
          </label>
          <textarea
            v-model="formRecipientsText"
            rows="2"
            class="input w-full font-mono text-sm"
            placeholder="ops@example.com, boss@example.com"
          />
        </div>

        <div class="flex flex-wrap items-center gap-3">
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input v-model="form.notify_email" type="checkbox" />
            发送邮件
          </label>
          <label class="flex items-center gap-2 text-sm text-gray-700 dark:text-gray-300">
            <input v-model="form.auto_disable_key" type="checkbox" :disabled="form.scope_type !== 'api_key'" />
            触发时自动禁用该 Key
          </label>
          <span class="text-xs text-gray-400">
            建议先只告警跑一周，确认没有误报再开启自动禁用。
          </span>
        </div>
      </div>

      <template #footer>
        <button class="btn btn-secondary" :disabled="saving" @click="dialogOpen = false">取消</button>
        <button class="btn btn-primary ml-2" :disabled="saving" @click="handleSubmit">
          {{ saving ? '保存中…' : '保存' }}
        </button>
      </template>
    </BaseDialog>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import {
  applyUsageAlertPresets,
  createUsageAlertRule,
  deleteUsageAlertRule,
  getUsageAlertDefaultRecipients,
  listUsageAlertEvents,
  listUsageAlertRules,
  previewUsageAlerts,
  runUsageAlertCheck,
  sendUsageAlertTestEmail,
  setUsageAlertDefaultRecipients,
  updateUsageAlertRule,
  type UsageAlertEvent,
  type UsageAlertPreviewItem,
  type UsageAlertRule,
  type UsageAlertRuleInput,
  type UsageAlertScopeType
} from '@/api/admin/usageAlerts'

const rules = ref<UsageAlertRule[]>([])
const events = ref<UsageAlertEvent[]>([])
const eventTotal = ref(0)
const preview = ref<UsageAlertPreviewItem[]>([])
const defaultRecipients = ref<string[]>([])
const defaultRecipientsText = ref('')
const busy = ref(false)
const saving = ref(false)
const dialogOpen = ref(false)
const editingId = ref<number | null>(null)
const notice = ref('')
const noticeType = ref<'success' | 'error'>('success')

const windowPresets = [
  { label: '3 小时', value: 180 },
  { label: '8 小时', value: 480 },
  { label: '24 小时', value: 1440 }
]

const emptyForm = (): UsageAlertRuleInput => ({
  name: '',
  description: '',
  enabled: true,
  scope_type: 'api_key',
  scope_id: null,
  window_minutes: 180,
  threshold_amount: 8,
  baseline_enabled: true,
  baseline_multiplier: 5,
  baseline_floor_amount: 5,
  baseline_days: 7,
  cooldown_minutes: 60,
  recipients: [],
  notify_email: true,
  auto_disable_key: false
})

const form = reactive<UsageAlertRuleInput>(emptyForm())
const formRecipientsText = ref('')

const sortedRules = computed(() =>
  [...rules.value].sort((a, b) => a.window_minutes - b.window_minutes || a.scope_type.localeCompare(b.scope_type))
)

function splitEmails(text: string): string[] {
  return text
    .split(/[,，\s]+/)
    .map((item) => item.trim())
    .filter(Boolean)
}

function money(value: number | null | undefined): string {
  if (value == null) return '—'
  return `¥${value >= 100 ? value.toFixed(2) : value.toFixed(4)}`
}

function formatTime(value: string | null): string {
  if (!value) return '—'
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return '—'
  return date.toLocaleString('zh-CN', { hour12: false })
}

function scopeLabel(scope: UsageAlertScopeType): string {
  if (scope === 'global') return '全站合计'
  if (scope === 'user') return '按用户'
  return '按 Key'
}

function windowLabel(minutes: number): string {
  if (minutes % 60 === 0) return `${minutes / 60} 小时`
  return `${minutes} 分钟`
}

function reasonLabel(reason: string): string {
  if (reason === 'absolute') return '超绝对阈值'
  if (reason === 'baseline') return '超历史基线'
  if (reason === 'both') return '绝对+基线'
  return reason
}

function flash(message: string, type: 'success' | 'error' = 'success') {
  notice.value = message
  noticeType.value = type
  window.setTimeout(() => {
    if (notice.value === message) notice.value = ''
  }, 6000)
}

async function loadRules() {
  const data = await listUsageAlertRules()
  rules.value = data.rules || []
}

async function loadEvents() {
  const data = await listUsageAlertEvents(50, 0)
  events.value = data.events || []
  eventTotal.value = data.total || 0
}

async function loadDefaults() {
  defaultRecipients.value = await getUsageAlertDefaultRecipients()
  defaultRecipientsText.value = defaultRecipients.value.join(', ')
}

async function loadPreview() {
  preview.value = await previewUsageAlerts()
}

async function loadAll() {
  busy.value = true
  try {
    await Promise.all([loadRules(), loadEvents(), loadDefaults()])
    await loadPreview()
  } catch (error: any) {
    flash(error?.message || '加载失败', 'error')
  } finally {
    busy.value = false
  }
}

function openCreate() {
  editingId.value = null
  Object.assign(form, emptyForm())
  formRecipientsText.value = ''
  dialogOpen.value = true
}

function openEdit(rule: UsageAlertRule) {
  editingId.value = rule.id
  Object.assign(form, {
    name: rule.name,
    description: rule.description,
    enabled: rule.enabled,
    scope_type: rule.scope_type,
    scope_id: rule.scope_id,
    window_minutes: rule.window_minutes,
    threshold_amount: rule.threshold_amount,
    baseline_enabled: rule.baseline_enabled,
    baseline_multiplier: rule.baseline_multiplier,
    baseline_floor_amount: rule.baseline_floor_amount,
    baseline_days: rule.baseline_days,
    cooldown_minutes: rule.cooldown_minutes,
    recipients: [...rule.recipients],
    notify_email: rule.notify_email,
    auto_disable_key: rule.auto_disable_key
  })
  formRecipientsText.value = rule.recipients.join(', ')
  dialogOpen.value = true
}

async function handleSubmit() {
  if (!form.name.trim()) {
    flash('请填写规则名称', 'error')
    return
  }
  saving.value = true
  try {
    const payload: UsageAlertRuleInput = { ...form, recipients: splitEmails(formRecipientsText.value) }
    if (editingId.value) {
      await updateUsageAlertRule(editingId.value, payload)
      flash('规则已更新')
    } else {
      await createUsageAlertRule(payload)
      flash('规则已创建')
    }
    dialogOpen.value = false
    await loadAll()
  } catch (error: any) {
    flash(error?.response?.data?.message || error?.message || '保存失败', 'error')
  } finally {
    saving.value = false
  }
}

async function toggleRule(rule: UsageAlertRule) {
  busy.value = true
  try {
    await updateUsageAlertRule(rule.id, {
      name: rule.name,
      description: rule.description,
      enabled: !rule.enabled,
      scope_type: rule.scope_type,
      scope_id: rule.scope_id,
      window_minutes: rule.window_minutes,
      threshold_amount: rule.threshold_amount,
      baseline_enabled: rule.baseline_enabled,
      baseline_multiplier: rule.baseline_multiplier,
      baseline_floor_amount: rule.baseline_floor_amount,
      baseline_days: rule.baseline_days,
      cooldown_minutes: rule.cooldown_minutes,
      recipients: rule.recipients,
      notify_email: rule.notify_email,
      auto_disable_key: rule.auto_disable_key
    })
    await loadRules()
  } catch (error: any) {
    flash(error?.response?.data?.message || '操作失败', 'error')
  } finally {
    busy.value = false
  }
}

async function handleDelete(rule: UsageAlertRule) {
  if (!window.confirm(`确定删除规则「${rule.name}」？历史触发记录会保留。`)) return
  busy.value = true
  try {
    await deleteUsageAlertRule(rule.id)
    flash('规则已删除')
    await loadAll()
  } catch (error: any) {
    flash(error?.response?.data?.message || '删除失败', 'error')
  } finally {
    busy.value = false
  }
}

async function handleApplyPresets() {
  busy.value = true
  try {
    const result = await applyUsageAlertPresets()
    flash(result.count > 0 ? `已创建 ${result.count} 条推荐规则` : '推荐规则已存在，无需重复创建')
    await loadAll()
  } catch (error: any) {
    flash(error?.response?.data?.message || '套用失败', 'error')
  } finally {
    busy.value = false
  }
}

async function handleCheck() {
  busy.value = true
  try {
    await runUsageAlertCheck()
    flash('已执行一轮检查；若命中会在触发历史里出现')
    await loadAll()
  } catch (error: any) {
    flash(error?.response?.data?.message || '检查失败', 'error')
  } finally {
    busy.value = false
  }
}

async function handleSaveDefaults() {
  busy.value = true
  try {
    const list = splitEmails(defaultRecipientsText.value)
    await setUsageAlertDefaultRecipients(list)
    defaultRecipients.value = list
    flash('默认收件人已保存')
  } catch (error: any) {
    flash(error?.response?.data?.message || '保存失败', 'error')
  } finally {
    busy.value = false
  }
}

async function handleSendTest() {
  busy.value = true
  try {
    const list = splitEmails(defaultRecipientsText.value)
    const result = await sendUsageAlertTestEmail(list)
    flash(`测试邮件已发送至 ${result.recipients.join(', ')}`)
  } catch (error: any) {
    flash(error?.response?.data?.message || error?.message || '发送失败', 'error')
  } finally {
    busy.value = false
  }
}

onMounted(loadAll)
</script>
