<template>
  <template v-for="item in items" :key="item.path">
    <!-- 分组（有子项）：仅切换展开态，不导航 -->
    <template v-if="item.children && item.children.length > 0">
      <button
        type="button"
        :class="[linkClass, 'w-full', {
          'sidebar-link-active': isGroupActive(item) && !isExpanded(item),
          'sidebar-link-collapsed': collapsed
        }]"
        :title="collapsed ? item.label : undefined"
        @click="handleGroupClick(item)"
      >
        <component :is="item.icon" v-if="item.icon" :class="iconClass" class="flex-shrink-0" />
        <span v-if="item.iconSvg" class="sidebar-svg-icon flex-shrink-0" :class="iconClass" v-html="sanitizeSvg(item.iconSvg)"></span>
        <span
          v-if="depth === 0"
          class="sidebar-label sidebar-label-flex"
          :class="{ 'sidebar-label-collapsed': collapsed }"
          :aria-hidden="collapsed ? 'true' : 'false'"
        >
          <span class="min-w-0 truncate">{{ item.label }}</span>
          <ChevronDownIcon
            class="h-4 w-4 flex-shrink-0 transition-transform duration-200"
            :class="isExpanded(item) ? 'rotate-180' : ''"
          />
        </span>
        <span v-else class="flex min-w-0 flex-1 items-center justify-between gap-1">
          <span class="min-w-0 truncate">{{ item.label }}</span>
          <ChevronDownIcon
            class="h-3.5 w-3.5 flex-shrink-0 transition-transform duration-200"
            :class="isExpanded(item) ? 'rotate-180' : ''"
          />
        </span>
      </button>
      <!-- 子层（递归：接入 Agent 之下还有多个工具页） -->
      <div
        v-if="!collapsed && isExpanded(item)"
        class="mb-1 border-l border-gray-200 pl-2 dark:border-dark-600"
        :class="depth === 0 ? 'ml-4' : 'ml-3'"
      >
        <SidebarNavList
          :items="item.children"
          :collapsed="collapsed"
          :indent="indent + 1"
          @navigate="(path: string) => emit('navigate', path)"
        />
      </div>
    </template>

    <!-- 普通项 -->
    <router-link
      v-else
      :to="item.path"
      :class="[linkClass, {
        'sidebar-link-active': isActive(item.path),
        'sidebar-link-collapsed': collapsed
      }]"
      :title="collapsed ? item.label : undefined"
      :data-tour="depth === 0 && item.path === '/keys' ? 'sidebar-my-keys' : undefined"
      @click="emit('navigate', item.path)"
    >
      <span v-if="item.iconSvg" class="sidebar-svg-icon flex-shrink-0" :class="iconClass" v-html="sanitizeSvg(item.iconSvg)"></span>
      <component :is="item.icon" v-else-if="item.icon" :class="iconClass" class="flex-shrink-0" />
      <span
        v-if="depth === 0"
        class="sidebar-label"
        :class="{ 'sidebar-label-collapsed': collapsed }"
        :aria-hidden="collapsed ? 'true' : 'false'"
      >{{ item.label }}</span>
      <span v-else class="min-w-0 truncate">{{ item.label }}</span>
    </router-link>
  </template>
</template>

<script setup lang="ts">
/**
 * 侧边栏导航列表（递归组件）。
 *
 * 动机：接口文档拆成「文本对话 / 视频生成 / 接入 Agent（下含多个工具页）」后，
 * 侧边栏出现第三层。原 AppSidebar 的分组渲染只写死了一层子项，且「我的账户」区
 * 与用户端两处是平铺的 v-for，无法表达嵌套 —— 抽出本组件后三处共享同一套
 * 分组 / 展开逻辑，以后再加层级也不用复制模板。
 *
 * 与原实现的对应关系（样式类完全沿用全局 style.css 的 sidebar-* 体系）：
 *   - depth 0（顶层）：`sidebar-link mb-0.5`，图标 h-5，label 走 sidebar-label 折叠语义
 *   - depth ≥ 1（子层）：`sidebar-link mb-0.5 py-1 text-sm`，图标 h-4，label 纯文本
 *   - 分组按钮：expandOnly 语义（只切换展开，不导航）；子层容器沿用 ml-4 + border-l
 *
 * 展开态：优先取用户点出来的 override；否则「当前路由命中的祖先链自动展开」。
 */
import { computed, h, ref } from 'vue'
import { useRoute } from 'vue-router'
import { sanitizeSvg } from '@/utils/sanitize'

// 与 AppSidebar 内联的折叠箭头保持同一形状
const ChevronDownIcon = {
  render: () =>
    h(
      'svg',
      { fill: 'none', viewBox: '0 0 24 24', stroke: 'currentColor', 'stroke-width': '1.5' },
      [
        h('path', {
          'stroke-linecap': 'round',
          'stroke-linejoin': 'round',
          d: 'm19.5 8.25-7.5 7.5-7.5-7.5'
        })
      ]
    )
}

export interface SidebarNavItem {
  path: string
  label: string
  icon?: unknown
  iconSvg?: string
  /** 简洁模式下隐藏（由调用方的 finalizeNav 统一过滤，组件内不重复处理） */
  hideInSimpleMode?: boolean
  children?: SidebarNavItem[]
  /** true = 该项只做展开/收起，不作为可导航入口 */
  expandOnly?: boolean
  featureFlag?: () => boolean | undefined
}

const props = withDefaults(defineProps<{
  items: SidebarNavItem[]
  collapsed?: boolean
  indent?: number
}>(), {
  collapsed: false,
  indent: 0,
})

const emit = defineEmits<{ navigate: [path: string] }>()

// 组件在 <template> 里以文件名自引用（递归渲染子层）
defineOptions({ name: 'SidebarNavList' })

const route = useRoute()
const depth = computed(() => props.indent)

const overrides = ref<Map<string, boolean>>(new Map())

const linkClass = computed(() =>
  depth.value === 0 ? 'sidebar-link mb-0.5' : 'sidebar-link mb-0.5 py-1 text-sm'
)
const iconClass = computed(() => (depth.value === 0 ? 'h-5 w-5' : 'h-4 w-4'))

/** 本列表（含各层后代）中所有可导航路径 —— 供「最长前缀胜出」判定使用。 */
const navPaths = computed(() => {
  const out: string[] = []
  const walk = (list: SidebarNavItem[]) => {
    for (const it of list) {
      if (it.path && !it.expandOnly) out.push(it.path)
      if (it.children && it.children.length > 0) walk(it.children)
    }
  }
  walk(props.items)
  return out
})

/**
 * 命中当前路由的**最长**路径 —— 同一时刻只有一个导航项被点亮。
 *
 * 🔴 必须取最长命中，不能单纯前缀匹配：代理商端「仪表盘」的路由就是 /agent，
 * 其余页是 /agent/profit、/agent/usage…，纯 startsWith 会让「仪表盘」在所有
 * /agent/* 页面上一直亮着（取而代之的是当前页那一项亮）。管理端同理：
 * /admin/channels 与 /admin/channels/monitor。
 */
const activePath = computed(() => {
  const current = route.path
  let best = ''
  for (const path of navPaths.value) {
    if ((current === path || current.startsWith(path + '/')) && path.length > best.length) {
      best = path
    }
  }
  return best
})

function isActive(path: string): boolean {
  const current = route.path
  if (current !== path && !current.startsWith(path + '/')) return false
  // 只有「最长命中」的那一项算激活；更短的前缀（如 /agent）让位给 /agent/profit。
  return activePath.value === path
}

function hasActiveDescendant(item: SidebarNavItem): boolean {
  if (!item.children) return false
  return item.children.some(
    (child) => isActive(child.path) || hasActiveDescendant(child)
  )
}

function isGroupActive(item: SidebarNavItem): boolean {
  return hasActiveDescendant(item)
}

function isExpanded(item: SidebarNavItem): boolean {
  const override = overrides.value.get(item.path)
  if (override !== undefined) return override
  return isGroupActive(item)
}

function toggleGroup(item: SidebarNavItem) {
  overrides.value.set(item.path, !isExpanded(item))
}

function handleGroupClick(item: SidebarNavItem) {
  // 折叠态下子层本就不可见（与原实现一致），点了也不展开
  if (props.collapsed) return
  toggleGroup(item)
}
</script>
