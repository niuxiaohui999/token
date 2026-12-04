/**
 * 视频分档（token 口径）档位标签的解析与组合。
 *
 * 后端把「输出分辨率 × 输入是否含视频」编码成一维标签（`480p` / `1080p+video`，
 * 见 service.VideoBillingTierLabel / ParseVideoBillingTier）。表单侧把它拆成两个
 * 下拉以便填写，但落库仍是同一个一维标签 —— 后端与历史数据都不需要改动。
 */

/**
 * 视频档位解析度词表。
 *
 * 与后端 service.LookupVideoBillingResolution 保持一致：判据不一致会让运营者填好的
 * 档位在保存时被悄悄丢弃，或者留下一条后端永远匹配不上的死行。
 */
export const VIDEO_TIER_RESOLUTIONS = ["480p", "720p", "1080p", "4k"] as const;

/** 输入含视频时的档位后缀，对应后端 service.VideoBillingTierVideoInputSuffix。 */
export const VIDEO_INPUT_SUFFIX = "+video";

/**
 * 走视频分档（token 口径）定价的平台。
 *
 * 与后端 domain.PlatformCtyunVideo / PlatformWujieVideo 一致：只有这两类平台的上游
 * 会按「输出分辨率 × 输入是否含视频」分档。其余平台（deepseek / anthropic / …）的
 * 分组仍用普通 token 定价卡 —— 它们没有分辨率档位，隐藏兜底成本价只会让基础价
 * 无处可填、无处可看。
 */
export const VIDEO_TIER_PLATFORMS = ["ctyun_video", "wujie_video"] as const;

/**
 * 判定某平台的分组是否应使用视频档位定价卡。
 *
 * 分组卡是「按平台决定形态」的：视频平台只填档位单价，其他平台照旧填兜底成本价 +
 * 上下文区间。判据与后端平台常量对齐，新增视频平台时两边一起改。
 */
export function supportsVideoTierPricingPlatform(
  platform: string | null | undefined,
): boolean {
  const normalized = (platform ?? "").trim().toLowerCase();
  return (VIDEO_TIER_PLATFORMS as readonly string[]).includes(normalized);
}

/** 视频档位标签拆开后的两个维度。 */
export interface VideoTierParts {
  resolution: string;
  videoInput: boolean;
}

/**
 * 把档位标签拆成「分辨率 + 是否含视频输入」两个维度。
 *
 * 返回 null 表示这不是一个合法档位（空串、词表外的分辨率）。与后端
 * service.ParseVideoBillingTier 同口径：忽略大小写与首尾空白，不认识的标签一律
 * 不算档位 —— 编造标签只会全部落空，却掩盖了真实问题。
 */
export function parseVideoTierLabel(
  label: string | null | undefined,
): VideoTierParts | null {
  const trimmed = (label ?? "").trim().toLowerCase();
  if (!trimmed) return null;
  const videoInput = trimmed.endsWith(VIDEO_INPUT_SUFFIX);
  const resolution = videoInput
    ? trimmed.slice(0, -VIDEO_INPUT_SUFFIX.length)
    : trimmed;
  if (!(VIDEO_TIER_RESOLUTIONS as readonly string[]).includes(resolution)) {
    return null;
  }
  return { resolution, videoInput };
}

/** 判定某个标签是否为视频档位（`480p` / `1080p+video`）。 */
export function isVideoTierLabel(label: string | null | undefined): boolean {
  return parseVideoTierLabel(label) !== null;
}

/**
 * 由两个维度拼回档位标签，与后端 service.VideoBillingTierLabel 同格式。
 */
export function composeVideoTierLabel(
  resolution: string,
  videoInput: boolean,
): string {
  return videoInput ? `${resolution}${VIDEO_INPUT_SUFFIX}` : resolution;
}

/**
 * 广场展示用标签：`480p+video` → `480p+input video`（2026-09-15 用户口径，
 * `+video` 语义含糊）。**仅展示层转换**，落库与后端匹配仍用一维原始标签。
 */
export function displayVideoTierLabel(label: string | null | undefined): string {
  const parts = parseVideoTierLabel(label);
  if (!parts) return label ?? "";
  return parts.videoInput
    ? `${parts.resolution}+input video`
    : parts.resolution;
}

/**
 * 广场展示排序：非视频档（上下文档）按 min_tokens 升序在前；视频档整体排后，
 * 且**不带视频输入的整组在前、带 +input video 的整组垫底**（组内按分辨率序）——
 * 避免 480p 与 480p+input video 交替穿插（2026-09-15 用户口径：
 * 「+input video 的都排后面，不和不加 input video 的穿插」）。
 */
export function sortTiersForDisplay<
  T extends { tier_label?: string | null; min_tokens?: number | null },
>(intervals: T[]): T[] {
  const rank = (iv: T): number | null => {
    const parts = parseVideoTierLabel(iv.tier_label);
    if (!parts) return null;
    // 组优先于分辨率：videoInput 组整体排在所有非 videoInput 组之后。
    return (
      (VIDEO_TIER_RESOLUTIONS as readonly string[]).indexOf(parts.resolution) +
      (parts.videoInput ? VIDEO_TIER_RESOLUTIONS.length : 0)
    );
  };
  const normal = intervals
    .filter((iv) => rank(iv) === null)
    .sort((a, b) => (a.min_tokens ?? 0) - (b.min_tokens ?? 0));
  const video = intervals
    .filter((iv) => rank(iv) !== null)
    .sort((a, b) => (rank(a) as number) - (rank(b) as number));
  return [...normal, ...video];
}
