import type { AccountPlatform, GroupPlatform } from '@/types'

export interface PlatformOption<T extends string = string> {
  value: T
  label: string
}

/**
 * Concrete upstream platforms supported by accounts and request routing.
 * Keep platform selectors derived from this catalog so newly added providers
 * do not silently disappear from list filters.
 *
 * 本站只保留两条上游链路（其余平台预设已移除）：
 *   - deepseek → 显示名「百度千帆」，上游为百度千帆 OpenAI 兼容网关
 *   - ctyun_video → 显示名「天翼云视频模型」，上游为天翼云 cdance 视频模型
 * value 为后端路由用的内部标识，勿轻易改动。
 */
export const CONCRETE_PLATFORM_OPTIONS = [
  { value: 'deepseek', label: '百度千帆' },
  { value: 'ctyun_video', label: '天翼云视频模型' },
  { value: 'wujie_video', label: '科华minimax' }
] as const satisfies readonly PlatformOption<AccountPlatform>[]

/** Platforms that can own a group. */
export const GROUP_PLATFORM_OPTIONS = [
  ...CONCRETE_PLATFORM_OPTIONS,
  { value: 'composite', label: 'Composite' }
] as const satisfies readonly PlatformOption<GroupPlatform>[]
