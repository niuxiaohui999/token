import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'

import EndpointDistributionChart from '../EndpointDistributionChart.vue'

const messages: Record<string, string> = {
  'usage.endpoint': 'Endpoint',
  'usage.endpointDistribution': 'Endpoint Distribution',
  'usage.inbound': 'Inbound',
  'usage.upstream': 'Upstream',
  'usage.path': 'Path',
  'admin.dashboard.requests': 'Requests',
  'admin.dashboard.tokens': 'Tokens',
  'admin.dashboard.actual': 'Actual',
  'admin.dashboard.standard': 'Standard',
  'admin.dashboard.metricTokens': 'By Tokens',
  'admin.dashboard.metricActualCost': 'By Actual Cost',
  'admin.dashboard.noDataAvailable': 'No data available',
  'dashboard.amount': 'Amount',
}

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

vi.mock('vue-chartjs', () => ({
  Doughnut: {
    props: ['data'],
    template: '<div class="chart-data">{{ JSON.stringify(data) }}</div>',
  },
}))

vi.mock('@/api/admin/dashboard', () => ({
  getUserBreakdown: vi.fn().mockResolvedValue({ users: [] }),
}))

describe('EndpointDistributionChart', () => {
  const endpointStats = [
    {
      endpoint: '/v1/messages',
      requests: 9,
      total_tokens: 1200,
      cost: 1.8,
      actual_cost: 0.1,
    },
    {
      endpoint: '/v1/chat/completions',
      requests: 4,
      total_tokens: 600,
      cost: 0.7,
      actual_cost: 0.9,
    },
  ]

  const mountChart = (props: Record<string, unknown>) =>
    mount(EndpointDistributionChart, {
      props: { endpointStats, ...props },
      global: {
        stubs: {
          LoadingSpinner: true,
        },
      },
    })

  it('renders 4 columns, standard cost column removed entirely', () => {
    const wrapper = mountChart({})

    expect(wrapper.text()).toContain('Actual')
    expect(wrapper.text()).not.toContain('Standard')
    expect(wrapper.findAll('thead th')).toHaveLength(4)
    expect(wrapper.findAll('tbody tr')[0].findAll('td')).toHaveLength(4)
    expect((wrapper.vm as any).$?.setupState.distributionColspan).toBe(4)
  })

  it('drops the standard cost column and relabels the billed column for the user view', () => {
    const wrapper = mountChart({ actualLabelKey: 'dashboard.amount' })

    // 成本口径整列消失，扣费列改称「金额」
    expect(wrapper.text()).toContain('Amount')
    expect(wrapper.text()).not.toContain('Standard')
    expect(wrapper.text()).not.toContain('Actual')
    // 接入点 + 请求 + Token + 金额 = 4 列
    expect(wrapper.findAll('thead th')).toHaveLength(4)
    expect(wrapper.findAll('tbody tr')[0].findAll('td')).toHaveLength(4)
    // 成本值不再出现（/v1/messages 的 cost 为 1.8）
    expect(wrapper.text()).not.toContain('1.80')
    // colspan 必须跟着收缩，否则展开的明细行会错位
    expect((wrapper.vm as any).$?.setupState.distributionColspan).toBe(4)
  })
})
