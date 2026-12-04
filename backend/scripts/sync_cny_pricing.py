#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""把 LiteLLM 美元价目表转换为人民币价目表（离线维护工具）。

背景
----
本平台的价格数据一律以人民币为基准口径：数据库、Go 内置兜底常量，以及
resources/model-pricing/model_prices_and_context_window.json 存的都是人民币值，
运行时代码中不存在任何汇率换算（pricing.remote_url 默认已置空，不再拉取上游）。

因此本脚本是全仓库**唯一**出现汇率的地方，并且只在人工维护价目表时离线跑一次。
代价是价格不再自动跟随上游：新增模型或上游调价时，重跑本脚本并重新发版即可。

用法
----
    # 首次迁移：就地换算已有的美元文件（先看 dry-run 结果）
    python backend/scripts/sync_cny_pricing.py --in-place --dry-run
    python backend/scripts/sync_cny_pricing.py --in-place

    # 日常维护：从上游拉最新美元目录，换算后覆盖本地文件
    python backend/scripts/sync_cny_pricing.py --from-upstream

    # 调整换算系数（默认 7.2，成本平价）
    python backend/scripts/sync_cny_pricing.py --from-upstream --rate 7.1

换算规则
--------
只换算「价格」语义的字段，判定条件：字段名含 cost 且不含 multiplier。
刻意排除以下字段（数值参与换算会破坏语义）：

  - long_context_input_cost_multiplier / long_context_output_cost_multiplier
      无量纲倍率（2.0 表示两倍），乘汇率后会把两倍变成十四点四倍
  - long_context_input_token_threshold / max_*_tokens / tool_use_system_prompt_tokens
      token 计数，与币种无关
  - provider_specific_entry
      区域与档位倍率（如 {"fast": 6.0, "us": 1.1}），后端未消费，原样保留
  - supports_* / mode / litellm_provider / deprecation_date 等非数值字段

  - search_context_cost_per_query 是嵌套价格对象，其数值逐项换算。
"""

from __future__ import annotations

import argparse
import json
import sys
import urllib.request
from decimal import Decimal
from pathlib import Path

# 上游 LiteLLM 美元目录（仅本脚本使用，运行时不依赖）
UPSTREAM_URL = (
    "https://raw.githubusercontent.com/BerriAI/litellm/main/"
    "model_prices_and_context_window.json"
)

# 默认换算系数：上游美元成本 × 7.2 = 人民币成本（成本平价）
DEFAULT_RATE = "7.2"

# 本地价目表路径
REPO_ROOT = Path(__file__).resolve().parents[2]
PRICING_FILE = (
    REPO_ROOT
    / "backend"
    / "resources"
    / "model-pricing"
    / "model_prices_and_context_window.json"
)

# 嵌套价格对象：其内部每个数值都是价格
NESTED_PRICE_KEYS = frozenset({"search_context_cost_per_query"})

# 字段名含 cost 但语义是倍率/计数，不换算
NEVER_SCALE = frozenset(
    {
        "long_context_input_cost_multiplier",
        "long_context_output_cost_multiplier",
    }
)


def is_price_field(key: str) -> bool:
    """字段名是否表示「价格」（需换算）。"""
    if key in NEVER_SCALE:
        return False
    if "multiplier" in key:
        return False
    return "cost" in key


def scale_number(value, rate: Decimal):
    """按系数缩放一个数值。

    用 Decimal 计算再转回 float：二进制浮点直接相乘会留下
    2.7000000000000004e-05 这类尾数，写进 JSON 后既难看又会被
    Go 侧的 float64 解析成同一个值但 diff 噪音极大。
    Decimal 走十进制乘法，float() 再取最近的可表示双精度值，
    repr 输出即为最短往返形式（2.7e-05）。
    """
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        return value
    exact = Decimal(repr(value)) * rate
    result = float(exact)
    # 极小价格（per token 级别）在乘以汇率后仍应是正数；
    # 若下溢为 0 则说明数据本身异常，保留原值以免把价格抹成免费。
    return value if result == 0.0 and value != 0 else result


def convert_entry(entry: dict, rate: Decimal) -> tuple[dict, int]:
    """换算单个模型条目，返回（新条目, 换算字段数）。"""
    out = {}
    changed = 0
    for key, value in entry.items():
        if key in NESTED_PRICE_KEYS and isinstance(value, dict):
            out[key] = {
                sub_key: scale_number(sub_value, rate)
                for sub_key, sub_value in value.items()
            }
            changed += len(value)
            continue
        if is_price_field(key):
            scaled = scale_number(value, rate)
            if scaled != value:
                changed += 1
            out[key] = scaled
            continue
        out[key] = value
    return out, changed


def convert_catalog(catalog: dict, rate: Decimal) -> tuple[dict, int, int]:
    """换算整份目录，返回（新目录, 换算字段数, 模型数）。"""
    converted = {}
    total_fields = 0
    for model, entry in catalog.items():
        if not isinstance(entry, dict):
            converted[model] = entry
            continue
        new_entry, changed = convert_entry(entry, rate)
        converted[model] = new_entry
        total_fields += changed
    return converted, total_fields, len(converted)


def load_json_bytes(raw: bytes) -> dict:
    return json.loads(raw.decode("utf-8"))


def dump_json_bytes(catalog: dict) -> bytes:
    """按仓库既有格式序列化：2 空格缩进 + CRLF + 末尾换行。"""
    text = json.dumps(catalog, indent=2, ensure_ascii=False)
    return (text + "\n").replace("\n", "\r\n").encode("utf-8")


def main() -> int:
    parser = argparse.ArgumentParser(description="生成人民币口径的模型价目表")
    source = parser.add_mutually_exclusive_group(required=True)
    source.add_argument(
        "--in-place",
        action="store_true",
        help="就地把现有价目表当作美元数据换算（首次迁移用）",
    )
    source.add_argument(
        "--from-upstream",
        action="store_true",
        help=f"从上游拉取美元目录后换算（{UPSTREAM_URL}）",
    )
    parser.add_argument(
        "--rate",
        default=DEFAULT_RATE,
        help=f"美元→人民币换算系数，默认 {DEFAULT_RATE}",
    )
    parser.add_argument(
        "--dry-run",
        action="store_true",
        help="只打印结果，不写回文件",
    )
    parser.add_argument(
        "--out",
        default=None,
        help="输出路径（默认覆盖 backend/resources/model-pricing 下的价目表）",
    )
    args = parser.parse_args()

    rate = Decimal(args.rate)
    out_path = Path(args.out).resolve() if args.out else PRICING_FILE

    if args.from_upstream:
        print(f"拉取上游：{UPSTREAM_URL}")
        with urllib.request.urlopen(UPSTREAM_URL, timeout=60) as resp:
            raw = resp.read()
    else:
        if not PRICING_FILE.exists():
            print(f"价目表不存在：{PRICING_FILE}", file=sys.stderr)
            return 1
        raw = PRICING_FILE.read_bytes()

    catalog = load_json_bytes(raw)
    converted, total_fields, model_count = convert_catalog(catalog, rate)

    print(f"换算系数：{rate}")
    print(f"模型条目：{model_count}")
    print(f"换算字段：{total_fields}")

    # 抽样对照，便于人工核对量纲
    for model in ("claude-3-7-sonnet-20250219", "gpt-5.6-sol"):
        before, after = catalog.get(model), converted.get(model)
        if not isinstance(before, dict) or not isinstance(after, dict):
            continue
        print(f"\n[{model}]")
        for key in sorted(before):
            if before[key] != after.get(key):
                print(f"  {key}: {before[key]!r} -> {after.get(key)!r}")
        for key in sorted(before):
            if is_price_field(key) and before[key] == after.get(key):
                print(f"  (未变) {key}: {before[key]!r}")

    payload = dump_json_bytes(converted)
    if args.dry_run:
        print(f"\n[dry-run] 未写回，将输出 {len(payload)} 字节到 {out_path}")
        return 0

    out_path.write_bytes(payload)
    print(f"\n已写入 {out_path}（{len(payload)} 字节）")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
