import { Chart as ChartJS } from 'chart.js'

/**
 * Chart.js 性能默认值（全局，只需执行一次）。
 *
 * 背景：仪表盘的图表在 Retina 屏上按 devicePixelRatio 放大 canvas 后备缓冲，
 * 2x 屏就是 4 倍像素；而 Chart.js 默认还会给「悬停」「tooltip 定位」都跑补间动画，
 * 鼠标每移动一像素都要整块重绘并重新补间，于是「加载」和「放上去」都会掉帧。
 *
 * 这里四项收敛都只削减开销，不改视觉语义：
 *   ① 画布降采样到 1.5x（1x 屏无变化）
 *   ② 悬停 / 尺寸变化不做补间
 *   ③ tooltip 跟手（默认有 400ms 定位动画）
 *   ④ 入场动画 1000ms → 300ms
 *
 * 用法：在图表组件 `ChartJS.register(...)` 之后调用一次即可，重复调用无副作用。
 * 注意：不要放进 main.ts —— 那会把 chart.js 静态拉进入口 chunk，首页用不到图表也要下载。
 */

interface ChartPerfOptions {
  /** canvas 后备缓冲的最大像素比，默认 1.5 */
  maxPixelRatio?: number
  /** 入场动画时长（毫秒），默认 300 */
  animationDuration?: number
}

let installed = false

/**
 * 是否 Safari / WebKit（macOS 与 iOS）。
 *
 * 必须排除 Chrome、Edge、Opera 的 UA —— 它们都带 "Safari" 字样。
 * 判这个是因为同一份图表配置在 Windows Chrome 上流畅、在 Mac Safari 上掉帧，
 * 差别在引擎：Apple 的 Canvas2D 在 Retina 下做文本栅格化和整块重绘的成本，
 * 明显高于 Blink + Skia。数据量、接口耗时都一致，所以只能按引擎降级。
 */
function isSafariLike(): boolean {
  const ua = navigator.userAgent
  if (!/Safari\//.test(ua)) return false
  return !/Chrome\/|Chromium\/|Edg\/|EdgA\/|EdgiOS\/|OPR\/|CriOS\/|FxiOS\//.test(ua)
}

export function installChartPerfDefaults(options: ChartPerfOptions = {}): void {
  if (installed || typeof window === 'undefined') return
  installed = true

  const { maxPixelRatio = 1.5, animationDuration = 300 } = options
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  const defaults = ChartJS.defaults as any

  const safari = isSafariLike()

  // ① Retina 降采样：2x → 1.5x，绘制面积少约 44%，肉眼几乎无差别。
  //    Safari 再降一档到 1x（面积再少 56%），这是它在 Retina 上不卡的关键一项；
  //    代价是线条略软，但 Safari 用户当前的痛点是卡，不是锐度。
  const ratioCap = safari ? 1 : maxPixelRatio
  defaults.devicePixelRatio = Math.min(window.devicePixelRatio || 1, ratioCap)

  // ② 悬停（active）、尺寸变化（resize）瞬时完成。
  //    否则 tooltip 会明显落后于指针，看起来就是「卡」。
  if (defaults.transitions?.active?.animation) defaults.transitions.active.animation.duration = 0
  if (defaults.transitions?.resize?.animation) defaults.transitions.resize.animation.duration = 0

  // ③ tooltip 默认有 400ms 的定位动画，跟手比平滑更重要。
  if (defaults.plugins?.tooltip) defaults.plugins.tooltip.animation = { duration: 0 }

  // ④ 入场动画缩短，减少首屏「图表慢慢描出来」的卡顿感。
  if (defaults.animation && typeof defaults.animation === 'object') {
    defaults.animation.duration = animationDuration
  }

  // ⑤ Safari：全部动画关死。
  //    tooltip 的 show/hide、dataset 的 active 过渡都由 transitions 驱动，
  //    每一项都会让 Safari 在 400ms 内连续整块重绘。Windows 上这些开销被
  //    GPU 合成吃掉看不出来，Safari 上就是肉眼可见的拖影和掉帧。
  if (safari) {
    defaults.animation = false
    if (defaults.transitions) {
      // 用 { animation: { duration: 0 } } 而不是 false：Chart.js 内部按结构读这些
      // 字段，赋 false 在某些路径上会拿不到 .animation 而抛错。
      const zero = { animation: { duration: 0 } }
      defaults.transitions.active = zero
      defaults.transitions.resize = zero
      defaults.transitions.show = zero
      defaults.transitions.hide = zero
      defaults.transitions.numbers = zero
    }
  }
}

/**
 * 长序列折线图的抽稀配置：点数少于 samples 时不生效，因此对小数据零成本。
 * 用于 30 天 / 小时粒度这类动辄几百上千点的趋势图。
 */
export const lineDecimation = {
  enabled: true,
  algorithm: 'lttb' as const,
  samples: 240
}
