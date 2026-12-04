package handler

import (
	"log/slog"

	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/repository"
	"github.com/smarttoken-foundry/stf/internal/server/middleware"
	"github.com/smarttoken-foundry/stf/internal/service"

	"github.com/gin-gonic/gin"
)

// ModelPlazaHandler 处理「模型广场」查询。
//
// 广场路由挂 OptionalJWT 中间件：匿名可访问（除非 require_auth 开启），带 token 则
// 识别用户。可见性规则（橱窗语义，与「可用渠道」的可绑定语义不同）：
//   - 匿名：仅非专属分组（订阅型照常展示）；
//   - 登录：非专属分组 + user_allowed_groups 授权或持有有效订阅的专属分组；
//     若该用户开启了公开分组限制，则公开分组同样需要落在授权集合内。
//
// 价格口径（2026-09-15 起收敛）：对外**只下发折算后的最终实付价**，不再下发任何
// 倍率字段，也不再下发官方参考价。分组默认倍率、用户专属倍率、条目级销售倍率、
// 生图独立倍率、分时倍率全部在本文件的 DTO 层折算进绝对价。这样即便对方直接看
// 响应报文（浏览器 F12 / curl），也无法反推出加价倍率。
type ModelPlazaHandler struct {
	plazaService   *service.ModelPlazaService
	apiKeyService  *service.APIKeyService
	settingService *service.SettingService
	agentRepo      *repository.AgentRepository
}

// NewModelPlazaHandler 创建模型广场 handler。
func NewModelPlazaHandler(
	plazaService *service.ModelPlazaService,
	apiKeyService *service.APIKeyService,
	settingService *service.SettingService,
	agentRepo *repository.AgentRepository,
) *ModelPlazaHandler {
	return &ModelPlazaHandler{
		plazaService:   plazaService,
		apiKeyService:  apiKeyService,
		settingService: settingService,
		agentRepo:      agentRepo,
	}
}

// -----------------------------------------------------------------------------
// 广场专用定价 DTO
//
// 为什么不复用 userSupportedModelPricing：那是与「可用渠道」接口共享的结构，里面的
// *_multiplier 字段没有 omitempty（加 omitempty 会改变既有契约），而模型广场必须保证
// 响应报文里连键名都不出现倍率。故此处独立定义一套只含绝对价的 DTO。
// -----------------------------------------------------------------------------

// modelPlazaInterval 广场定价区间：只保留档位信息与绝对价。
type modelPlazaInterval struct {
	MinTokens         int      `json:"min_tokens"`
	MaxTokens         *int     `json:"max_tokens"`
	TierLabel         string   `json:"tier_label,omitempty"`
	InputPrice        *float64 `json:"input_price"`
	OutputPrice       *float64 `json:"output_price"`
	CacheWritePrice   *float64 `json:"cache_write_price"`
	CacheWrite1hPrice *float64 `json:"cache_write_1h_price"`
	CacheReadPrice    *float64 `json:"cache_read_price"`
	PerRequestPrice   *float64 `json:"per_request_price"`
}

// modelPlazaPricing 广场定价：所有价格均为已折算的最终实付价。
type modelPlazaPricing struct {
	BillingMode       string               `json:"billing_mode"`
	InputPrice        *float64             `json:"input_price"`
	OutputPrice       *float64             `json:"output_price"`
	CacheWritePrice   *float64             `json:"cache_write_price"`
	CacheWrite1hPrice *float64             `json:"cache_write_1h_price"`
	CacheReadPrice    *float64             `json:"cache_read_price"`
	ImageInputPrice   *float64             `json:"image_input_price"`
	ImageOutputPrice  *float64             `json:"image_output_price"`
	PerRequestPrice   *float64             `json:"per_request_price"`
	Intervals         []modelPlazaInterval `json:"intervals"`
}

// modelPlazaTimePricingPeriod 分时时段（配置时区当天 [start, end)）。
//
// 只给「时段 + 该时段的实付单价」，不给倍率：时段价已在服务端把分组/用户/条目/
// 时段各层倍率折算完毕，前端直接渲染即可。
type modelPlazaTimePricingPeriod struct {
	StartTime       string   `json:"start_time"`
	EndTime         string   `json:"end_time"`
	InputPrice      *float64 `json:"input_price,omitempty"`
	OutputPrice     *float64 `json:"output_price,omitempty"`
	CacheWritePrice *float64 `json:"cache_write_price,omitempty"`
	CacheReadPrice  *float64 `json:"cache_read_price,omitempty"`
	PerRequestPrice *float64 `json:"per_request_price,omitempty"`
	// Intervals 档位价在该时段的取值（视频分档模型用）。
	//
	// 上面那组平价字段对视频分档模型是无意义的：那里装的是「兜底基础价 × 时段倍率」，
	// 而该模型的计费单位是档位价，兜底价不是任何一档的真实单价。故按档下发，
	// 前端逐档渲染，不去拿平价硬算。
	Intervals []modelPlazaInterval `json:"intervals,omitempty"`
}

// modelPlazaTimePricing 计费会生效的分时时段（仅倍率 ≠ 1 的时段）。
// WeekdaysOnly 为 true 时时段仅周一至周五生效，周末整天按标准价计费。
type modelPlazaTimePricing struct {
	Timezone     string                        `json:"timezone"`
	WeekdaysOnly bool                          `json:"weekdays_only,omitempty"`
	Periods      []modelPlazaTimePricingPeriod `json:"periods"`
}

// modelPlazaModel 广场模型条目：仅实收口径的最终定价。
type modelPlazaModel struct {
	Name     string             `json:"name"`
	Platform string             `json:"platform"`
	Pricing  *modelPlazaPricing `json:"pricing"`
	// HasOfficialLadder 该模型的官方价目带多档阶梯；仅供「分组关闭阶梯计费时实付
	// 只展示基础档」的提示判断使用。官方参考价本身已不再下发。
	HasOfficialLadder bool `json:"has_official_ladder,omitempty"`
	// LongContextBasis 多档时的计价基准："whole_request"（整单按档）| "marginal"（仅超出部分）。
	LongContextBasis string `json:"long_context_basis,omitempty"`
	// TimePricing 分时时段及其折算后单价；无分时配置省略。
	TimePricing *modelPlazaTimePricing `json:"time_pricing,omitempty"`
	// VideoTierPricing 为 true 时 pricing.intervals 是视频档位价（分辨率 × 是否含视频），
	// 与 token 上下文阶梯量纲不同：档位价与 token 数无关且输入输出同价，
	// 前端据此把档位渲染成单列「档位 → 单价」而非输入/输出两列。
	VideoTierPricing bool `json:"video_tier_pricing,omitempty"`
	// PricingUnavailable 与计费侧 fail-closed 判据同源：条目命中但一个价都没配（或没条目
	// 且不在内置价卡），展示价全是探针 0。前端渲染「-」，不得显示 0.00（会被误读成免费）。
	PricingUnavailable bool `json:"pricing_unavailable,omitempty"`
	// IsVideo 为 true 表示该模型属视频生成平台（ctyun_video / wujie_video）。
	// 前端据此提供「文本 / 视频」模态筛选。判据走真实平台（service 层已算好），
	// 不泄露平台字符串本身。
	IsVideo bool `json:"is_video,omitempty"`
	// Vendor 模型厂商（按名称前缀推断：deepseek/bytedance/zhipu/moonshot/baidu/alibaba/other）。
	// 前端据此提供厂商筛选 chip。
	Vendor string `json:"vendor,omitempty"`
	// Discount 折扣（折）：该模型生效的销售倍率 × 10，供卡片右上角「官方价 N 折」角标
	// 使用。仅在倍率落在 (0,1) 时有值（省略即不打折）。这是一个折算后的展示数，
	// 不是倍率字段 —— 广场对客的「只给绝对价」约束（见本文件顶部）仍然成立。
	Discount float64 `json:"discount,omitempty"`
	// Maintenance 为 true 表示该模型当前没有可调度上游在供（仅由暂停调度的账号映射）：
	// 前端整卡灰化并在右上角显示「维护中」。纯展示状态标记，不泄露任何账号侧信息。
	Maintenance bool `json:"maintenance,omitempty"`
}

// modelPlazaGroup 广场分组条目（白名单字段，倍率一律不下发）。
type modelPlazaGroup struct {
	ID               int64  `json:"id"`
	Name             string `json:"name"`
	Description      string `json:"description"`
	Platform         string `json:"platform"`
	SubscriptionType string `json:"subscription_type"`
	// 高峰窗口只披露时段本身，不披露倍数（价格已在各模型价目里折算）。
	PeakRateEnabled bool   `json:"peak_rate_enabled"`
	PeakStart       string `json:"peak_start"`
	PeakEnd         string `json:"peak_end"`
	IsExclusive     bool   `json:"is_exclusive"`
	// 分组是否启用长上下文阶梯计费；关闭时模型实付列只展示最低档/基础价。
	LongContextPricingEnabled bool              `json:"long_context_pricing_enabled"`
	Models                    []modelPlazaModel `json:"models"`
}

// modelPlazaResponse 广场页响应。
type modelPlazaResponse struct {
	Description string            `json:"description"`
	Groups      []modelPlazaGroup `json:"groups"`
}

// Get 返回模型广场数据。
// GET /api/v1/model-plaza
func (h *ModelPlazaHandler) Get(c *gin.Context) {
	if h.settingService == nil {
		response.NotFound(c, "Model plaza is not enabled")
		return
	}
	rt := h.settingService.GetModelPlazaRuntime(c.Request.Context())
	if !rt.Enabled {
		response.NotFound(c, "Model plaza is not enabled")
		return
	}

	subject, authed := middleware.GetAuthSubjectFromContext(c)
	if rt.RequireAuth && !authed {
		response.Unauthorized(c, "Authentication required")
		return
	}

	groups, err := func() ([]service.PlazaGroup, error) {
		// 2026-10-10 0.2.99：观看者是代理商本人或其子用户时，伪分组（「全部模型」）
		// 按**代理链**分叉展示（成本倍率 × 代理商倍率 × agent_sale_multiplier）——
		// 管理员/匿名/普通用户仍看平台链。查询失败降级为平台链（与匿名同价）。
		if authed && h.agentRepo != nil {
			viewerMults, verr := h.agentRepo.ViewerAgentGroups(c.Request.Context(), subject.UserID)
			if verr != nil {
				slog.Warn("model_plaza_viewer_agent_groups_failed", "error", verr, "user_id", subject.UserID)
			} else if len(viewerMults) > 0 {
				return h.plazaService.ListGroupsForViewer(c.Request.Context(), viewerMults)
			}
		}
		return h.plazaService.ListGroups(c.Request.Context())
	}()
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}

	// allowedGroups == nil 表示匿名；登录用户恒为非 nil（可能为空集合）。
	var allowedGroups map[int64]struct{}
	var restrictPublicGroups bool
	var userRates map[int64]float64
	if authed {
		allowedGroups, restrictPublicGroups, err = h.apiKeyService.GetUserGroupVisibility(c.Request.Context(), subject.UserID)
		if err != nil {
			// 可见性数据拿不到时不能静默降级成匿名视图（会错漏专属分组），直接报错。
			response.ErrorFrom(c, err)
			return
		}
		userRates, err = h.apiKeyService.GetUserGroupRates(c.Request.Context(), subject.UserID)
		if err != nil {
			// 专属倍率仅是展示增强，失败降级为分组默认倍率。
			slog.Warn("model_plaza_user_rates_failed", "error", err, "user_id", subject.UserID)
			userRates = nil
		}
	}

	visible := filterPlazaVisibleGroups(groups, allowedGroups, restrictPublicGroups)

	out := make([]modelPlazaGroup, 0, len(visible))
	for i := range visible {
		out = append(out, toModelPlazaGroupDTO(&visible[i], userRates))
	}
	response.Success(c, modelPlazaResponse{
		Description: rt.Description,
		Groups:      out,
	})
}

// filterPlazaVisibleGroups 按登录态裁剪分组可见性。
// allowedGroups == nil 表示匿名（仅非专属）；非 nil 包含普通授权及有效订阅分组。
// restrictPublicGroups 为 true 时，公开分组也必须落在 allowedGroups 内，否则用户会
// 在广场看到自己实际绑定不了的分组。
func filterPlazaVisibleGroups(
	groups []service.PlazaGroup,
	allowedGroups map[int64]struct{},
	restrictPublicGroups bool,
) []service.PlazaGroup {
	visible := make([]service.PlazaGroup, 0, len(groups))
	for _, g := range groups {
		// ID=0 是统一路由伪分组（「全部模型」白名单总览），始终可见。
		if g.ID != 0 && (g.IsExclusive || (restrictPublicGroups && allowedGroups != nil)) {
			if allowedGroups == nil {
				continue
			}
			if _, ok := allowedGroups[g.ID]; !ok {
				continue
			}
		}
		visible = append(visible, g)
	}
	return visible
}

// toModelPlazaGroupDTO 将 service 层广场分组映射为白名单 DTO。
//
// 所有倍率在这一步折算进价格，产出的 DTO 不再携带任何倍率字段。
func toModelPlazaGroupDTO(g *service.PlazaGroup, userRates map[int64]float64) modelPlazaGroup {
	var userRate *float64
	if rate, ok := userRates[g.ID]; ok {
		userRate = &rate
	}

	models := make([]modelPlazaModel, 0, len(g.Models))
	for i := range g.Models {
		m := &g.Models[i]
		// 每行生效倍率：条目级销售倍率 > 用户专属倍率 > 分组默认倍率。
		baseRate := plazaEffectiveRate(m, g, userRate)
		baseRequestRate := plazaRequestRate(m, g, baseRate)
		// 代理商分组：展示价 = 代理商销售价 = 代理商成本价 × 代理商销售倍率
		// = 标准价 × (条目成本倍率 × 代理商倍率) × 代理商销售倍率。
		// 2026-10-10 拆分：条目配了 agent_sale_multiplier（代理商在「定价管理」页设的
		// 对客价）时**优先**取它，不再跟平台销售倍率走；未配置回落旧链（兼容拆分前
		// 存量数据）。该折算对 token 价与按次价同源，与计费侧
		// 「actual = total × 代理商销售倍率」同源，避免展示价与扣费价分叉。
		// 平台分组不进此分支，展示价逐分不变。
		if factor := plazaAgentCostFactor(m, g); factor != 1 {
			if asm := plazaAgentSaleMultiplier(m); asm != nil {
				baseRate = *asm * factor
				baseRequestRate = *asm * factor
			} else {
				baseRate *= factor
				baseRequestRate *= factor
			}
		}
		pricing := toModelPlazaPricing(m.Pricing, baseRate, baseRequestRate)

		models = append(models, modelPlazaModel{
			Name: m.Name,
			// 供货平台不下发：模型的真实上游平台（deepseek/ctyun_video/…）属内部路由
			// 信息，对客暴露等于泄露供货渠道（曾把 deepseek 显示成「百度千帆」、
			// ctyun_video 原文直出）。统一回填分组平台，前端「模型平台 ≠ 分组平台
			// 才显示徽章」的逻辑因此恒不渲染。
			Platform:           g.Platform,
			Pricing:            pricing,
			HasOfficialLadder:  hasOfficialLadder(m.OfficialPricing),
			LongContextBasis:   string(m.LongContextBasis),
			TimePricing:        toModelPlazaTimePricing(m.TimePricing, pricing),
			VideoTierPricing:   m.VideoTierPricing,
			PricingUnavailable: m.PricingUnavailable,
			IsVideo:            m.IsVideo,
			Vendor:             m.Vendor,
			Discount:           m.Discount,
			Maintenance:        m.Maintenance,
		})
	}

	return modelPlazaGroup{
		ID:                        g.ID,
		Name:                      g.Name,
		Description:               g.Description,
		Platform:                  g.Platform,
		SubscriptionType:          g.SubscriptionType,
		PeakRateEnabled:           g.PeakRateEnabled,
		PeakStart:                 g.PeakStart,
		PeakEnd:                   g.PeakEnd,
		IsExclusive:               g.IsExclusive,
		LongContextPricingEnabled: g.LongContextPricingEnabled,
		Models:                    models,
	}
}

// plazaEffectiveRate 该行的 token/缓存价生效倍率
// （条目级销售倍率 > 用户专属倍率 > 分组默认倍率，与计费侧口径一致）。
func plazaEffectiveRate(m *service.PlazaModel, g *service.PlazaGroup, userRate *float64) float64 {
	rate := g.RateMultiplier
	if userRate != nil {
		rate = *userRate
	}
	if m.Pricing != nil && m.Pricing.SaleMultiplier != nil && *m.Pricing.SaleMultiplier > 0 {
		rate = *m.Pricing.SaleMultiplier
	}
	return rate
}

// plazaAgentCostFactor 代理商成本折算因子 = 条目成本倍率 × 代理商倍率。
// 平台直营分组（AgentCostFactor == 0）恒为 1，展示价逐分不变。
func plazaAgentCostFactor(m *service.PlazaModel, g *service.PlazaGroup) float64 {
	if g == nil || g.AgentCostFactor <= 0 {
		return 1
	}
	entry := 1.0
	if m.Pricing != nil && m.Pricing.CostMultiplier != nil && *m.Pricing.CostMultiplier > 0 {
		entry = *m.Pricing.CostMultiplier
	}
	return entry * g.AgentCostFactor
}

// plazaAgentSaleMultiplier 条目级代理商销售倍率（未配置 / ≤ 0 返回 nil）。
// 2026-10-10 拆分：与平台销售倍率（plazaEffectiveRate 里的 SaleMultiplier）各走各的链。
func plazaAgentSaleMultiplier(m *service.PlazaModel) *float64 {
	if m == nil || m.Pricing == nil || m.Pricing.AgentSaleMultiplier == nil || *m.Pricing.AgentSaleMultiplier <= 0 {
		return nil
	}
	return m.Pricing.AgentSaleMultiplier
}

// plazaRequestRate 按次/按图价的生效倍率：图片计费模型且分组开启生图独立倍率时取
// 分组独立倍率，否则与 token 价同倍率。
func plazaRequestRate(m *service.PlazaModel, g *service.PlazaGroup, tokenRate float64) float64 {
	if m.Pricing == nil {
		return tokenRate
	}
	if m.Pricing.BillingMode == service.BillingModeImage && g.ImageRateIndependent {
		return g.ImageRateMultiplier
	}
	return tokenRate
}

// hasOfficialLadder 官方价目是否带多档阶梯（用于关闭阶梯计费时的提示判断）。
func hasOfficialLadder(p *service.PlazaOfficialPricing) bool {
	return p != nil && len(p.Intervals) > 1
}

// toModelPlazaPricing 把渠道定价折算成广场专用的最终价 DTO。
//
// 折算顺序不可颠倒：区间相对倍率必须先以「未折算的基础价」为基准解析成绝对价，
// 再把基础价与区间价统一乘生效倍率，否则基础价会被折算两次。
//
//   - rate        token / 缓存价倍率（条目级 > 用户专属 > 分组默认）
//   - requestRate 按次 / 按图价倍率（生图独立倍率开启时与 rate 不同）
func toModelPlazaPricing(p *service.ChannelModelPricing, rate, requestRate float64) *modelPlazaPricing {
	if p == nil {
		return nil
	}

	billingMode := string(p.BillingMode)
	if billingMode == "" {
		billingMode = string(service.BillingModeToken)
	}

	out := &modelPlazaPricing{
		BillingMode:       billingMode,
		InputPrice:        p.InputPrice,
		OutputPrice:       p.OutputPrice,
		CacheWritePrice:   p.CacheWritePrice,
		CacheWrite1hPrice: p.CacheWrite1hPrice,
		CacheReadPrice:    p.CacheReadPrice,
		ImageInputPrice:   p.ImageInputPrice,
		ImageOutputPrice:  p.ImageOutputPrice,
		PerRequestPrice:   p.PerRequestPrice,
		Intervals:         make([]modelPlazaInterval, 0, len(p.Intervals)),
	}

	for _, iv := range p.Intervals {
		merged := modelPlazaInterval{
			MinTokens:       iv.MinTokens,
			MaxTokens:       iv.MaxTokens,
			TierLabel:       iv.TierLabel,
			InputPrice:      resolveTierPrice(iv.InputPrice, iv.InputMultiplier, p.InputPrice),
			OutputPrice:     resolveTierPrice(iv.OutputPrice, iv.OutputMultiplier, p.OutputPrice),
			CacheWritePrice: resolveTierPrice(iv.CacheWritePrice, iv.CacheWriteMultiplier, p.CacheWritePrice),
			CacheReadPrice:  resolveTierPrice(iv.CacheReadPrice, iv.CacheReadMultiplier, p.CacheReadPrice),
			// 区间按次价与基础按次价同源；该字段在 token 模型里恒为 nil。
			PerRequestPrice: iv.PerRequestPrice,
		}
		// 与前端历史口径一致：未显式配 1h 写价时沿用 5m 写价，其次按倍率折算。
		switch {
		case iv.CacheWrite1hPrice != nil:
			merged.CacheWrite1hPrice = iv.CacheWrite1hPrice
		case merged.CacheWritePrice != nil:
			merged.CacheWrite1hPrice = merged.CacheWritePrice
		default:
			merged.CacheWrite1hPrice = resolveTierPrice(nil, iv.CacheWriteMultiplier, p.CacheWrite1hPrice)
		}
		out.Intervals = append(out.Intervals, merged)
	}

	// 基础价与区间价统一乘生效倍率。
	out.InputPrice = scalePrice(out.InputPrice, rate)
	out.OutputPrice = scalePrice(out.OutputPrice, rate)
	out.CacheWritePrice = scalePrice(out.CacheWritePrice, rate)
	out.CacheWrite1hPrice = scalePrice(out.CacheWrite1hPrice, rate)
	out.CacheReadPrice = scalePrice(out.CacheReadPrice, rate)
	out.ImageInputPrice = scalePrice(out.ImageInputPrice, rate)
	out.ImageOutputPrice = scalePrice(out.ImageOutputPrice, rate)
	out.PerRequestPrice = scalePrice(out.PerRequestPrice, requestRate)

	for i := range out.Intervals {
		iv := &out.Intervals[i]
		iv.InputPrice = scalePrice(iv.InputPrice, rate)
		iv.OutputPrice = scalePrice(iv.OutputPrice, rate)
		iv.CacheWritePrice = scalePrice(iv.CacheWritePrice, rate)
		iv.CacheWrite1hPrice = scalePrice(iv.CacheWrite1hPrice, rate)
		iv.CacheReadPrice = scalePrice(iv.CacheReadPrice, rate)
		iv.PerRequestPrice = scalePrice(iv.PerRequestPrice, requestRate)
	}

	return out
}

// scalePrice 按倍率缩放价格；nil 透传。
func scalePrice(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	scaled := *v * factor
	return &scaled
}

// resolveTierPrice 区间价的绝对优先解析：显式绝对价 > 基础价 × 区间倍率 > 基础价。
func resolveTierPrice(absolute, multiplier, base *float64) *float64 {
	if absolute != nil {
		return absolute
	}
	if base == nil {
		return nil
	}
	if multiplier == nil {
		return base
	}
	resolved := *base * *multiplier
	return &resolved
}

// toModelPlazaTimePricing 把分时时段折算成「时段 + 该时段实付单价」。
// base 为已乘生效倍率的价格，时段价 = base × 时段倍率。
func toModelPlazaTimePricing(p *service.TimePricingSchedule, base *modelPlazaPricing) *modelPlazaTimePricing {
	if p == nil || len(p.Periods) == 0 || base == nil {
		return nil
	}
	periods := make([]modelPlazaTimePricingPeriod, 0, len(p.Periods))
	for _, period := range p.Periods {
		out := modelPlazaTimePricingPeriod{
			StartTime:       period.StartTime,
			EndTime:         period.EndTime,
			InputPrice:      scalePrice(base.InputPrice, period.Multiplier),
			OutputPrice:     scalePrice(base.OutputPrice, period.Multiplier),
			CacheWritePrice: scalePrice(base.CacheWritePrice, period.Multiplier),
			CacheReadPrice:  scalePrice(base.CacheReadPrice, period.Multiplier),
			PerRequestPrice: scalePrice(base.PerRequestPrice, period.Multiplier),
		}
		// 档位价同样按本时段倍率折算：档位价与平价同源（都是一次计费的单价），
		// 只是量纲挂在档位标签上，逐档缩放即可。
		if len(base.Intervals) > 0 {
			out.Intervals = make([]modelPlazaInterval, 0, len(base.Intervals))
			for _, iv := range base.Intervals {
				out.Intervals = append(out.Intervals, modelPlazaInterval{
					MinTokens:         iv.MinTokens,
					MaxTokens:         iv.MaxTokens,
					TierLabel:         iv.TierLabel,
					InputPrice:        scalePrice(iv.InputPrice, period.Multiplier),
					OutputPrice:       scalePrice(iv.OutputPrice, period.Multiplier),
					CacheWritePrice:   scalePrice(iv.CacheWritePrice, period.Multiplier),
					CacheWrite1hPrice: scalePrice(iv.CacheWrite1hPrice, period.Multiplier),
					CacheReadPrice:    scalePrice(iv.CacheReadPrice, period.Multiplier),
					PerRequestPrice:   scalePrice(iv.PerRequestPrice, period.Multiplier),
				})
			}
		}
		periods = append(periods, out)
	}
	return &modelPlazaTimePricing{Timezone: p.Timezone, WeekdaysOnly: p.WeekdaysOnly, Periods: periods}
}
