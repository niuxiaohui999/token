import type {
  IntervalFormEntry,
  PricingFormEntry,
} from "@/components/admin/channel/types";
import { isVideoTierLabel } from "@/components/admin/channel/videoTierLabel";

/**
 * 档位标签的解析/组合与词表在 components 层（`videoTierLabel.ts`），这里只做
 * 分组页专用的再导出与筛选，避免 `components → views` 的反向依赖。
 *
 * 兼容旧引用路径：`views/admin/__tests__/groupsPricingIntervals.spec.ts` 与
 * PricingEntryCard 历史上都从本文件取这些符号。
 */
export {
  VIDEO_TIER_RESOLUTIONS,
  VIDEO_INPUT_SUFFIX,
  VIDEO_TIER_PLATFORMS,
  parseVideoTierLabel,
  composeVideoTierLabel,
  isVideoTierLabel,
  supportsVideoTierPricingPlatform,
} from "@/components/admin/channel/videoTierLabel";
export type { VideoTierParts } from "@/components/admin/channel/videoTierLabel";

/** 存在「成本价」的判据：非 null/undefined 且去掉空白后非空（`0` 算已配置）。 */
function hasCostPrice(value: number | string | null | undefined): boolean {
  if (value === null || value === undefined) return false;
  return String(value).trim() !== "";
}

/** 视频平台分组定价条目的缺价问题。 */
export type VideoTierPriceIssue =
  | {
      /**
       * 有档位行但没填成本单价。后端 `GetIntervalPricingByTier` 要求该档「至少配了
       * 输入或输出单价」，两个都空时直接跳过该行 ⇒ 这一档取不到价，回落到基础价。
       */
      kind: "unpricedTierRow";
      entryIndex: number;
      models: string[];
      tierLabel: string;
    }
  | {
      /**
       * 既无档位行、也无条目级成本价。`applyTokenOverrides` 会把 `BasePricing` 兜底成
       * 空的 `ModelPricing`，该模型静默按 0 出账（`billing_service` 只在 pricing 为 nil
       * 时报 `ErrModelPricingUnavailable`，而此刻非 nil）。
       */
      kind: "missingPrice";
      entryIndex: number;
      models: string[];
    };

/**
 * 视频档位卡提交前的缺价校验，返回第一个问题；全部合格返回 null。
 *
 * 视频档位卡隐藏了「默认成本价」整块（每个档位各自给成本单价），但后端在档位未命中时
 * 仍会回落到条目级基础价 —— `GetIntervalPricing` 无匹配 token 区间时返回
 * `resolved.BasePricing`。所以在视频卡里「价格有没有着落」只有两处出口：**填了价的档位行**
 * 与 **条目级基础成本价**。两者皆无就是静默按 0 出账。
 *
 * 两条判据（按顺序）：
 * 1. **每个档位行都要填价** —— 空档位行比没有这一行更糟：没有该行时请求回落基础价，
 *    而空行会被 `GetIntervalPricingByTier` 跳过、同样回落基础价，却让人以为这一档配好了。
 * 2. **一个档位行都没有时，必须有条目级成本价**。
 *
 * 非 token 模式条目不走这套取价路径，跳过。
 */
export function findVideoTierPriceIssue(
  entries: PricingFormEntry[] | undefined,
): VideoTierPriceIssue | null {
  const list = entries || [];
  for (let idx = 0; idx < list.length; idx++) {
    const entry = list[idx];
    if (entry.billing_mode !== "token") continue;
    const tierRows = (entry.intervals || []).filter((iv) =>
      isVideoTierLabel(iv.tier_label),
    );
    for (const row of tierRows) {
      if (!hasCostPrice(row.input_price) && !hasCostPrice(row.output_price)) {
        return {
          kind: "unpricedTierRow",
          entryIndex: idx,
          models: entry.models || [],
          tierLabel: String(row.tier_label ?? "").trim().toLowerCase(),
        };
      }
    }
    if (tierRows.length > 0) continue;
    if (hasCostPrice(entry.input_price) || hasCostPrice(entry.output_price)) {
      continue;
    }
    return { kind: "missingPrice", entryIndex: idx, models: entry.models || [] };
  }
  return null;
}

/**
 * 分组「按 token 计费」卡片提交时只保留视频档位行。
 *
 * 分组卡片同时承载两类 intervals：官方预设驱动的上下文阶梯（分组页不提供入口）
 * 与运营者填的视频档位 token 单价。后端在分组命中时同样会丢掉非档位行，前端同步
 * 剔除可避免「填了保存后不见」的错觉，也让提交内容与后端实际采用的口径一致。
 */
export function selectGroupTokenModeIntervals(
  intervals: IntervalFormEntry[] | undefined,
): IntervalFormEntry[] {
  return (intervals || []).filter((iv) => isVideoTierLabel(iv.tier_label));
}
