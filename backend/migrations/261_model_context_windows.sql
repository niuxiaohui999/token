-- 261_model_context_windows.sql
-- 模型上下文窗口登记：每模型的上下文窗口（token）与可选输出 token 硬上限。
--
-- 用途（0.6.73 网关热路径预检）：ChatCompletions 取并发槽位之前，网关本地估算输入
-- token 并对照此表做预检——
--   * 输入单独超窗口（含安全边距）→ 立即 400，请求不再占槽排队等上游拒；
--   * 输入 + max_tokens 超窗口 → 钳制 max_tokens 为「窗口 - 输入 - 边距」后放行。
-- 动机：deepseek-harness 等 agent 客户端按「窗口 - 输入」推算 max_tokens，
-- 估算差 1 个 token 就触发上游 ContextWindowExceeded 400，客户端再带同样上下文
-- 重试形成等待风暴（2026-11-26 实测 3 天 89 条，全部此类）。
--
-- 未登记的模型 = 不做预检（保持现状，绝不因缺数据误伤请求）。
-- 数据口径：model 统一小写存公开模型名；窗口值来源 = 上游官方规格 / 上游报错实测 /
-- 管理端「模型上下文」页维护。
CREATE TABLE IF NOT EXISTS model_context_windows (
    model             TEXT        PRIMARY KEY,
    context_window    INTEGER     NOT NULL CHECK (context_window > 0),
    max_output_tokens INTEGER,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE model_context_windows IS '模型上下文窗口登记（网关热路径预检 / max_tokens 钳制）；无条目即不检查';
COMMENT ON COLUMN model_context_windows.model IS '小写模型名（对外公开名，如 qwen3.8-27b）';
COMMENT ON COLUMN model_context_windows.context_window IS '模型上下文窗口（token，输入+输出总量）';
COMMENT ON COLUMN model_context_windows.max_output_tokens IS '输出 token 硬上限（可选，NULL = 不限制）；设置后任何请求的 max_tokens 都会被钳到该值以内';

-- 种子数据：qwen3.8-27b = 262144 来自 2026-11-26 上游 LiteLLM 报错实测
-- （"maximum context length is 262144 tokens"）。其余模型待管理端补充。
INSERT INTO model_context_windows (model, context_window, max_output_tokens) VALUES
    ('qwen3.8-27b', 262144, NULL)
ON CONFLICT (model) DO NOTHING;
