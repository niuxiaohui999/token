package service

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"
)

// 用户余额流水（user_balance_ledger）的领域类型与仓储契约。
//
// 设计要点：
//   - 金额一律是**带符号**的余额变动量（+ 入账 / − 出账），与 users.balance 同精度。
//   - kind 是给人看的细类，category 是给账务用的大类；对账等式只依赖 category：
//     期初 + income − expense − consume = 期末。
//   - 用户端账单**只露实付**（actual_cost 口径），不暴露平台成本账（total_cost）。
//     流水天然只有实付，因此本模块不需要额外做字段裁剪。

// 余额变动细类（user_balance_ledger.kind）。
const (
	BalanceLedgerKindAdminAdjust       = "admin_adjust"        // 管理员调整余额（加/减）
	BalanceLedgerKindAdminSet          = "admin_set"           // 管理员置值（差额入账）
	BalanceLedgerKindRedeem            = "redeem"              // 卡密兑换
	BalanceLedgerKindPayment           = "payment"             // 在线充值履约
	BalanceLedgerKindRefund            = "refund"              // 退款扣回
	BalanceLedgerKindRefundRollback    = "refund_rollback"     // 退款失败回滚返还
	BalanceLedgerKindPromo             = "promo"               // 优惠码赠送
	BalanceLedgerKindAffiliateRebate   = "affiliate_rebate"    // 邀请返利转入
	BalanceLedgerKindAgentAllocate     = "agent_allocate"      // 代理商给子用户充值
	BalanceLedgerKindAgentReclaim      = "agent_reclaim"       // 代理商扣回子用户余额
	BalanceLedgerKindAgentUserRecharge = "agent_user_recharge" // 名下属用户充值入代理商人头余额
	BalanceLedgerKindAgentWithdrawal   = "agent_withdrawal"    // 代理商出款（申请扣余额 / 驳回退回）
	BalanceLedgerKindUsage             = "usage"               // 按量计费扣费
	BalanceLedgerKindBatchImageHold    = "batch_image_hold"    // 批量生图预扣（转冻结）
	BalanceLedgerKindBatchImageSettle  = "batch_image_settle"  // 批量生图结算（差额回补）
	BalanceLedgerKindBatchImageRelease = "batch_image_release" // 批量生图解冻（退回余额）
	BalanceLedgerKindOAuthBonus        = "oauth_bonus"         // 首绑第三方登录赠送
	BalanceLedgerKindSignupGrant       = "signup_grant"        // 建号时的初始余额（注册赠送/管理员建号）
	BalanceLedgerKindSystem            = "system"              // 系统修正
)

// 账务大类（user_balance_ledger.category）。
//
// 四个大类互斥且穷尽，因此对账等式恒成立：
//
//	期初 + income − expense − consume + frozen = 期末
//
// 其中 frozen 是「余额 ↔ 冻结额」的内部搬运净额（批量生图预扣为负、解冻为正），
// 单独成类是为了不让它污染「入账/消费」两个对用户有意义的数字——一次预扣+解冻
// 净额为零，但它确实是两次真实的余额变动，必须落账否则期初推算会漂。
const (
	BalanceLedgerCategoryIncome  = "income"  // 入账：余额增加
	BalanceLedgerCategoryExpense = "expense" // 出账：余额减少的非消费项（退款扣回等）
	BalanceLedgerCategoryConsume = "consume" // 消费：按量计费扣费
	BalanceLedgerCategoryFrozen  = "frozen"  // 冻结搬运：余额 ↔ frozen_balance
)

// 关联单据类型（user_balance_ledger.ref_type）。
const (
	BalanceLedgerRefRedeemCode        = "redeem_code"
	BalanceLedgerRefPaymentOrder      = "payment_order"
	BalanceLedgerRefUsageLog          = "usage_log"
	BalanceLedgerRefAgentWalletLedger = "agent_wallet_ledger"
	BalanceLedgerRefPromoCode         = "promo_code"
	BalanceLedgerRefAffiliate         = "affiliate_ledger"
	BalanceLedgerRefUser              = "user"
	BalanceLedgerRefBatchImage        = "batch_image_job"
)

// 账单拆分维度。
const (
	BillDimensionModel  = "model"
	BillDimensionAPIKey = "api_key"
	BillDimensionGroup  = "group"
	BillDimensionDay    = "day"
	// BillDimensionDayModel 按「北京时间自然日 × 模型」拆分（2026-10-15 借鉴百度云计费项账单：
	// 每行 = 某天某模型的用量与金额，Key=日期、Label=模型名，前端按日期分组呈现逐日账单）。
	BillDimensionDayModel = "day_model"
)

// BalanceLedgerEntry 是一条待落库的余额流水。
//
// BalanceBefore/BalanceAfter 为「已知则带上」的快照：在同一事务内变更余额的路径
// 能顺手拿到，历史回填拿不到（留 nil）。它们只用于展示，不参与对账计算。
type BalanceLedgerEntry struct {
	UserID        int64
	Kind          string
	Category      string
	Amount        float64
	BalanceBefore *float64
	BalanceAfter  *float64
	FrozenAfter   *float64
	RefType       string
	RefID         string
	RefNo         string
	Note          string
	OperatorID    *int64
	CreatedAt     *time.Time
}

// BalanceLedgerFilter 是明细账查询过滤条件。
type BalanceLedgerFilter struct {
	Kinds     []string
	Category  string
	StartTime *time.Time
	EndTime   *time.Time
	Keyword   string
}

// BalanceLedgerRow 是明细账的一行（对外返回结构）。
type BalanceLedgerRow struct {
	ID            int64     `json:"id"`
	UserID        int64     `json:"user_id"`
	Kind          string    `json:"kind"`
	KindLabel     string    `json:"kind_label"`
	Category      string    `json:"category"`
	Amount        float64   `json:"amount"`
	BalanceBefore *float64  `json:"balance_before"`
	BalanceAfter  *float64  `json:"balance_after"`
	FrozenAfter   *float64  `json:"frozen_after"`
	RefType       string    `json:"ref_type"`
	RefID         string    `json:"ref_id"`
	RefNo         string    `json:"ref_no"`
	Note          string    `json:"note"`
	OperatorID    *int64    `json:"operator_id"`
	CreatedAt     time.Time `json:"created_at"`
}

// BalanceCategorySum 是按账务大类的汇总。
// Amount 是**带符号的原始净额**：income 恒为非负；expense/consume 恒为非正；
// frozen 可正可负。展示层的「扣了多少」由 Service 取绝对值后再输出。
type BalanceCategorySum struct {
	Category string  `json:"category"`
	Amount   float64 `json:"amount"`
	Count    int64   `json:"count"`
}

// BalanceKindSum 是按细类的汇总。
type BalanceKindSum struct {
	Kind      string  `json:"kind"`
	KindLabel string  `json:"kind_label"`
	Category  string  `json:"category"`
	Amount    float64 `json:"amount"`
	Count     int64   `json:"count"`
}

// BillBreakdownRow 是账单按维度拆分的行。
type BillBreakdownRow struct {
	Key                 string  `json:"key"`
	Label               string  `json:"label"`
	Requests            int64   `json:"requests"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	ActualCost          float64 `json:"actual_cost"`
}

// BillDailyPoint 是账单的按日趋势点（北京时间自然日）。
type BillDailyPoint struct {
	Date                string  `json:"date"`
	Requests            int64   `json:"requests"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	ActualCost          float64 `json:"actual_cost"`
}

// BillRecord 是流水账单行（借鉴百度云「流水账单」：每行 = 一个计费周期 × 模型的账单，
// 带可引用的确定性账单编号，便于客服对账与人工核验）。
//
// 账单编号由 (日期, 模型) 确定性推导（SHA-256 截断），同一天同一模型的编号恒定；
// 编号不落库、不作为幂等键——账的事实来源始终是 user_balance_ledger 与 usage_logs。
type BillRecord struct {
	BillNo              string  `json:"bill_no"`
	Day                 string  `json:"day"`          // 北京时间自然日 YYYY-MM-DD
	PeriodStart         string  `json:"period_start"` // RFC3339，当日 00:00 (Asia/Shanghai)
	PeriodEnd           string  `json:"period_end"`   // RFC3339，当日 24:00
	Model               string  `json:"model"`
	Requests            int64   `json:"requests"`
	InputTokens         int64   `json:"input_tokens"`
	OutputTokens        int64   `json:"output_tokens"`
	CacheCreationTokens int64   `json:"cache_creation_tokens"`
	CacheReadTokens     int64   `json:"cache_read_tokens"`
	ActualCost          float64 `json:"actual_cost"`
	Status              string  `json:"status"` // settled | running
	StatusLabel         string  `json:"status_label"`
}

// 流水账单状态：历史自然日已随账期闭合（已结算）；当天仍在实时累计。
const (
	BillRecordStatusSettled = "settled"
	BillRecordStatusRunning = "running"
)

// GenerateBillNo 由 (日期, 模型) 确定性生成账单编号：STF20261014-3f2a1b9c。
func GenerateBillNo(day, model string) string {
	sum := sha256.Sum256([]byte(day + "|" + model))
	return fmt.Sprintf("STF%s-%x", strings.ReplaceAll(day, "-", ""), sum[:4])
}

// BillStatement 是账期对账单。
//
// 期初/期末都是**推算式**而非快照：
//
//	期初 = 当前余额 − 期初之后(含本期)的全部流水合计
//	期末 = 当前余额 − 期末之后的全部流水合计
//
// 这样 期初 + income − expense − consume == 期末 恒成立，不会因为缺少历史快照而漂。
// 代价是：如果流水本身的覆盖不完整（例如账期起点早于流水表建立时间），推出来的期初
// 会失真，因此额外给出 LedgerSince / CoverageComplete 让前端能明确提示。
type BillStatement struct {
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
	PeriodLabel string `json:"period_label"`
	Timezone    string `json:"timezone"`

	OpeningBalance float64 `json:"opening_balance"`
	Income         float64 `json:"income"`
	Expense        float64 `json:"expense"`
	Consume        float64 `json:"consume"`
	// FrozenNet 是冻结搬运净额（预扣为负、解冻为正），对账等式中的独立一项。
	FrozenNet      float64 `json:"frozen_net"`
	ClosingBalance float64 `json:"closing_balance"`
	CurrentBalance float64 `json:"current_balance"`

	IncomeCount  int64 `json:"income_count"`
	ExpenseCount int64 `json:"expense_count"`
	ConsumeCount int64 `json:"consume_count"`
	FrozenCount  int64 `json:"frozen_count"`

	// 本期消费的 Token 口径（与 usage_logs.actual_cost 同源）
	Requests            int64 `json:"requests"`
	InputTokens         int64 `json:"input_tokens"`
	OutputTokens        int64 `json:"output_tokens"`
	CacheCreationTokens int64 `json:"cache_creation_tokens"`
	CacheReadTokens     int64 `json:"cache_read_tokens"`

	LedgerSince *time.Time `json:"ledger_since"`
	// ConsumeLedgerSince 是**消费类流水**（category='consume'）最早一条的时间。
	// 消费流水只能从本功能上线时开始记，因此它可能明显晚于 LedgerSince。
	ConsumeLedgerSince *time.Time `json:"consume_ledger_since"`
	// CoverageComplete = 余额覆盖 && 消费覆盖。前端据此显示提示，不要只看其中一个。
	CoverageComplete        bool                 `json:"coverage_complete"`
	BalanceCoverageComplete bool                 `json:"balance_coverage_complete"`
	ConsumeCoverageComplete bool                 `json:"consume_coverage_complete"`
	ByCategory              []BalanceCategorySum `json:"by_category"`
	ByKind                  []BalanceKindSum     `json:"by_kind"`
	ByModel                 []BillBreakdownRow   `json:"by_model"`
}

// BalanceLedgerRecorder 是「写一条余额流水」的最小能力。
//
// 单独抽出来是为了让服务层依赖最小面：绝大多数业务只需要写，不需要读。
// 实现必须做到**跟随调用方 context 上的事务**（同事务写），否则余额与流水会脱节。
type BalanceLedgerRecorder interface {
	Record(ctx context.Context, entry *BalanceLedgerEntry) error
}

// BalanceLedgerAdjuster 由「能保证余额变更与流水同事务」的仓储实现。
//
// 服务层通过类型断言按需使用：断言成功就走原子路径（管理员调账必须走这条），
// 失败则退化为「先改余额、再尽力补一条流水」并记录告警。
type BalanceLedgerAdjuster interface {
	AdjustBalanceWithLedger(ctx context.Context, id int64, delta float64, entry *BalanceLedgerEntry) (BalanceChange, error)
	SetBalanceWithLedger(ctx context.Context, id int64, value float64, entry *BalanceLedgerEntry) (BalanceChange, error)
}

// BalanceLedgerRepository 是余额流水仓储契约。
type BalanceLedgerRepository interface {
	BalanceLedgerRecorder

	// List 按条件分页返回明细账，返回 (行, 总数)。
	List(ctx context.Context, userID int64, filter BalanceLedgerFilter, page, pageSize int) ([]BalanceLedgerRow, int64, error)

	// ListAll 按条件返回明细账（供导出使用），limit <= 0 时使用默认上限。
	ListAll(ctx context.Context, userID int64, filter BalanceLedgerFilter, limit int) ([]BalanceLedgerRow, error)

	// SumAmountFrom 汇总 from（含）之后的全部余额变动量，用于推算期初余额。
	SumAmountFrom(ctx context.Context, userID int64, from time.Time) (float64, error)

	// SumByCategory 汇总 [start, end) 内各账务大类的变动量。
	SumByCategory(ctx context.Context, userID int64, start, end time.Time) ([]BalanceCategorySum, error)

	// SumByKind 汇总 [start, end) 内各细类的变动量。
	SumByKind(ctx context.Context, userID int64, start, end time.Time) ([]BalanceKindSum, error)

	// EarliestRecordedAt 返回该用户最早一条流水的时间；无流水时返回 nil。
	EarliestRecordedAt(ctx context.Context, userID int64) (*time.Time, error)

	// EarliestConsumeRecordedAt 返回该用户最早一条**消费类**流水（category='consume'）的时间；
	// 无消费流水时返回 nil。用于判断「本期消费」这个数字是否可信。
	EarliestConsumeRecordedAt(ctx context.Context, userID int64) (*time.Time, error)

	// HasSignupGrant 判断该用户是否存在「建号初始余额」流水（kind='signup_grant'）。
	//
	// 有它就意味着这个用户是**在本功能上线之后**创建的，其余额从零开始就被完整记账，
	// 因此哪怕创建时间晚于账期起点，期初金额（0）也是可信的。
	HasSignupGrant(ctx context.Context, userID int64) (bool, error)

	// Breakdown 按维度（model / api_key / group）拆分 [start, end) 内的消费与用量。
	Breakdown(ctx context.Context, userID int64, dimension string, start, end time.Time) ([]BillBreakdownRow, error)

	// TokenTotals 返回 [start, end) 内的请求数与各项 token 合计。
	TokenTotals(ctx context.Context, userID int64, start, end time.Time) (requests, input, output, cacheCreation, cacheRead int64, err error)
}

// BalanceLedgerKindLabel 返回细类的中文标签（用于导出与前端展示）。
func BalanceLedgerKindLabel(kind string) string {
	switch kind {
	case BalanceLedgerKindAdminAdjust:
		return "管理员调整"
	case BalanceLedgerKindAdminSet:
		return "管理员置值"
	case BalanceLedgerKindRedeem:
		return "卡密兑换"
	case BalanceLedgerKindPayment:
		return "在线充值"
	case BalanceLedgerKindRefund:
		return "退款扣回"
	case BalanceLedgerKindRefundRollback:
		return "退款回滚返还"
	case BalanceLedgerKindPromo:
		return "优惠码赠送"
	case BalanceLedgerKindAffiliateRebate:
		return "邀请返利"
	case BalanceLedgerKindAgentAllocate:
		return "代理商充值"
	case BalanceLedgerKindAgentReclaim:
		return "代理商扣回"
	case BalanceLedgerKindAgentUserRecharge:
		return "子用户充值入账"
	case BalanceLedgerKindUsage:
		return "用量消费"
	case BalanceLedgerKindBatchImageHold:
		return "批量生图预扣"
	case BalanceLedgerKindBatchImageSettle:
		return "批量生图结算"
	case BalanceLedgerKindBatchImageRelease:
		return "批量生图解冻"
	case BalanceLedgerKindOAuthBonus:
		return "首次绑定赠送"
	case BalanceLedgerKindSignupGrant:
		return "注册赠送"
	case BalanceLedgerKindSystem:
		return "系统修正"
	default:
		return kind
	}
}

// BalanceLedgerCategoryLabel 返回账务大类的中文标签。
func BalanceLedgerCategoryLabel(category string) string {
	switch category {
	case BalanceLedgerCategoryIncome:
		return "入账"
	case BalanceLedgerCategoryExpense:
		return "出账"
	case BalanceLedgerCategoryConsume:
		return "消费"
	case BalanceLedgerCategoryFrozen:
		return "冻结调整"
	default:
		return category
	}
}

// NormalizeBalanceLedgerCategory 归一化账务大类；非法值按金额符号推导。
func NormalizeBalanceLedgerCategory(category string, amount float64) string {
	switch category {
	case BalanceLedgerCategoryIncome, BalanceLedgerCategoryExpense,
		BalanceLedgerCategoryConsume, BalanceLedgerCategoryFrozen:
		return category
	}
	if amount < 0 {
		return BalanceLedgerCategoryExpense
	}
	return BalanceLedgerCategoryIncome
}

// BalanceLedgerKindCategory 是细类 → 账务大类的默认映射，
// 供调用方在构造 entry 时省去手填 category。
func BalanceLedgerKindCategory(kind string) string {
	switch kind {
	case BalanceLedgerKindUsage, BalanceLedgerKindBatchImageSettle:
		return BalanceLedgerCategoryConsume
	case BalanceLedgerKindRefund, BalanceLedgerKindAgentReclaim:
		return BalanceLedgerCategoryExpense
	case BalanceLedgerKindBatchImageHold, BalanceLedgerKindBatchImageRelease:
		return BalanceLedgerCategoryFrozen
	default:
		return BalanceLedgerCategoryIncome
	}
}
