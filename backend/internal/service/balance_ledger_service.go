package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // 内嵌时区库：容器里没有 tzdata 时也能按 Asia/Shanghai 切账期

	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
)

// BillingTimezoneName 是账单账期的唯一时区口径。
//
// 平台此前并存三套时区：全局 usage_dashboard_* 按 UTC 分桶、分组日汇总按服务器时区、
// 用户接口还支持用户级时区参数。账单必须只有一个口径，按产品要求统一为北京时间。
const BillingTimezoneName = "Asia/Shanghai"

// billingLocation 是账期切分使用的时区。中国不实行夏令时，因此即使 tzdata 缺失，
// 退化到固定 UTC+8 也与时区库结果完全一致。
var billingLocation = func() *time.Location {
	loc, err := time.LoadLocation(BillingTimezoneName)
	if err != nil {
		return time.FixedZone("CST", 8*60*60)
	}
	return loc
}()

// BillingLocation 返回账期时区（只读使用）。
func BillingLocation() *time.Location { return billingLocation }

// maxBillExportRows 是单次账单导出的行数硬上限，防止一个超长账期把内存打爆。
const maxBillExportRows = 50000

// BalanceLedgerService 提供用户账单能力：余额明细账、账期对账单、多维拆分、导出取数。
type BalanceLedgerService struct {
	repo     BalanceLedgerRepository
	userRepo UserRepository
}

var (
	defaultLedgerRecorderMu sync.RWMutex
	defaultLedgerRecorder   BalanceLedgerRecorder
)

// RegisterDefaultBalanceLedgerRecorder 注册全局默认的余额流水记录器。
//
// 为什么要一个全局默认值，而不是全部走构造注入：
// 写入流水是横切能力，理论上应当逐服务注入；但本项目的依赖图由 Google Wire 生成，
// 而 cmd/server/wire_gen.go 是签入仓库的产物——新增注入点必须同步重新生成依赖图，
// 漏一处就会让账单缺一整类数据，且不会有任何编译期报错。
// 让 BalanceLedgerService 在构造时自注册为默认记录器，可以让「新增记账点」
// 变成一处改动，同时保留 SetBalanceLedger 的显式覆盖能力。
func RegisterDefaultBalanceLedgerRecorder(recorder BalanceLedgerRecorder) {
	defaultLedgerRecorderMu.Lock()
	defer defaultLedgerRecorderMu.Unlock()
	defaultLedgerRecorder = recorder
}

// DefaultBalanceLedgerRecorder 返回全局默认记录器；未注册时返回 nil（调用方需容忍）。
func DefaultBalanceLedgerRecorder() BalanceLedgerRecorder {
	defaultLedgerRecorderMu.RLock()
	defer defaultLedgerRecorderMu.RUnlock()
	return defaultLedgerRecorder
}

// ResolveBalanceLedgerRecorder 解析实际使用的记录器：显式注入优先，否则回退到全局默认。
func ResolveBalanceLedgerRecorder(explicit BalanceLedgerRecorder) BalanceLedgerRecorder {
	if explicit != nil {
		return explicit
	}
	return DefaultBalanceLedgerRecorder()
}

// NewBalanceLedgerService 构造账单服务，并把它注册为全局默认流水记录器。
func NewBalanceLedgerService(repo BalanceLedgerRepository, userRepo UserRepository) *BalanceLedgerService {
	svc := &BalanceLedgerService{repo: repo, userRepo: userRepo}
	RegisterDefaultBalanceLedgerRecorder(svc)
	return svc
}

// Repo 暴露仓储，供只需要写流水的地方（Read 之外的最小面）。
func (s *BalanceLedgerService) Repo() BalanceLedgerRepository {
	if s == nil {
		return nil
	}
	return s.repo
}

// Record 写入一条余额流水，并按 BalanceLedgerRecorder 的契约返回错误。
//
// 这是**严格**版本：调用方拿到错误后自行决定是「记 CRITICAL 日志继续」还是
// 「中断主流程回滚」。之所以能保持严格，是因为绝大多数余额变更本就发生在 DB 事务里，
// 而底层走 clientFromContext ⇒ 同事务写入；写失败通常意味着事务已经出问题，
// 此时把错误咽掉才是最危险的。
//
// 需要「失败只打日志、绝不打断」的场景请显式调用 RecordBestEffort。
func (s *BalanceLedgerService) Record(ctx context.Context, entry *BalanceLedgerEntry) error {
	return s.RecordStrict(ctx, entry)
}

// RecordStrict 写入一条余额流水并返回错误。
func (s *BalanceLedgerService) RecordStrict(ctx context.Context, entry *BalanceLedgerEntry) error {
	if s == nil || s.repo == nil {
		return errors.New("balance ledger service is not configured")
	}
	return s.repo.Record(ctx, entry)
}

// RecordBestEffort 写入一条余额流水，失败只记日志、不返回错误。
//
// 适用于「主流程已经不可回退」的场景（例如余额已改但事务已提交），
// 此时宁可留下一条 CRITICAL 日志交给人工补账，也不要让用户看到一个自相矛盾的报错。
func (s *BalanceLedgerService) RecordBestEffort(ctx context.Context, entry *BalanceLedgerEntry) {
	if s == nil || s.repo == nil || entry == nil {
		return
	}
	if err := s.repo.Record(ctx, entry); err != nil {
		logger.LegacyPrintf("service.balance_ledger",
			"record balance ledger failed: user_id=%d kind=%s amount=%.8f ref_type=%s ref_id=%s err=%v",
			entry.UserID, entry.Kind, entry.Amount, entry.RefType, entry.RefID, err)
	}
}

// List 返回当前用户的余额明细账（分页）。
func (s *BalanceLedgerService) List(ctx context.Context, userID int64, filter BalanceLedgerFilter, page, pageSize int) ([]BalanceLedgerRow, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, errors.New("balance ledger service is not configured")
	}
	rows, total, err := s.repo.List(ctx, userID, filter, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

// ListAll 返回导出所需的全部明细。
func (s *BalanceLedgerService) ListAll(ctx context.Context, userID int64, filter BalanceLedgerFilter) ([]BalanceLedgerRow, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("balance ledger service is not configured")
	}
	return s.repo.ListAll(ctx, userID, filter, maxBillExportRows)
}

// Statement 组装账期对账单。
func (s *BalanceLedgerService) Statement(ctx context.Context, userID int64, start, end time.Time, label string) (*BillStatement, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("balance ledger service is not configured")
	}
	if !end.After(start) {
		return nil, fmt.Errorf("账单账期不合法：结束时间必须晚于开始时间")
	}

	statement := &BillStatement{
		PeriodStart: start.In(billingLocation).Format(time.RFC3339),
		PeriodEnd:   end.In(billingLocation).Format(time.RFC3339),
		PeriodLabel: label,
		Timezone:    BillingTimezoneName,
		ByCategory:  []BalanceCategorySum{},
		ByKind:      []BalanceKindSum{},
		ByModel:     []BillBreakdownRow{},
	}

	// 当前余额是唯一的「真值锚点」，期初/期末都由它反推，因此对账等式恒成立。
	currentBalance := 0.0
	if s.userRepo != nil {
		user, err := s.userRepo.GetByID(ctx, userID)
		if err != nil {
			return nil, fmt.Errorf("get user for statement: %w", err)
		}
		currentBalance = user.Balance
	}
	statement.CurrentBalance = roundLedgerAmount(currentBalance)

	sumFromStart, err := s.repo.SumAmountFrom(ctx, userID, start)
	if err != nil {
		return nil, err
	}
	sumFromEnd, err := s.repo.SumAmountFrom(ctx, userID, end)
	if err != nil {
		return nil, err
	}
	statement.OpeningBalance = roundLedgerAmount(currentBalance - sumFromStart)
	statement.ClosingBalance = roundLedgerAmount(currentBalance - sumFromEnd)

	categorySums, err := s.repo.SumByCategory(ctx, userID, start, end)
	if err != nil {
		return nil, err
	}
	for _, item := range categorySums {
		statement.ByCategory = append(statement.ByCategory, BalanceCategorySum{
			Category: item.Category,
			Amount:   roundLedgerAmount(item.Amount),
			Count:    item.Count,
		})
		switch item.Category {
		case BalanceLedgerCategoryIncome:
			statement.Income = roundLedgerAmount(item.Amount)
			statement.IncomeCount = item.Count
		case BalanceLedgerCategoryExpense:
			statement.Expense = roundLedgerAmount(-item.Amount)
			statement.ExpenseCount = item.Count
		case BalanceLedgerCategoryConsume:
			statement.Consume = roundLedgerAmount(-item.Amount)
			statement.ConsumeCount = item.Count
		case BalanceLedgerCategoryFrozen:
			statement.FrozenNet = roundLedgerAmount(item.Amount)
			statement.FrozenCount = item.Count
		}
	}

	kindSums, err := s.repo.SumByKind(ctx, userID, start, end)
	if err != nil {
		return nil, err
	}
	for _, item := range kindSums {
		statement.ByKind = append(statement.ByKind, BalanceKindSum{
			Kind:      item.Kind,
			KindLabel: item.KindLabel,
			Category:  item.Category,
			Amount:    roundLedgerAmount(item.Amount),
			Count:     item.Count,
		})
	}

	byModel, err := s.repo.Breakdown(ctx, userID, BillDimensionModel, start, end)
	if err != nil {
		return nil, err
	}
	statement.ByModel = byModel

	requests, input, output, cacheCreation, cacheRead, err := s.repo.TokenTotals(ctx, userID, start, end)
	if err != nil {
		return nil, err
	}
	statement.Requests = requests
	statement.InputTokens = input
	statement.OutputTokens = output
	statement.CacheCreationTokens = cacheCreation
	statement.CacheReadTokens = cacheRead

	earliest, err := s.repo.EarliestRecordedAt(ctx, userID)
	if err != nil {
		return nil, err
	}
	consumeEarliest, err := s.repo.EarliestConsumeRecordedAt(ctx, userID)
	if err != nil {
		return nil, err
	}
	signupGranted, err := s.repo.HasSignupGrant(ctx, userID)
	if err != nil {
		return nil, err
	}
	statement.LedgerSince = earliest
	statement.ConsumeLedgerSince = consumeEarliest

	// 覆盖度必须**分开判断**，否则会向用户谎报「已完整覆盖」：
	//
	//   - 余额流水：最早一条流水不晚于账期起点即可（历史靠 redeem_codes 回填过）。
	//     两种例外：
	//       a) 用户在本功能上线后才建号（有 signup_grant 流水）⇒ 其余额从 0 起就被完整记账，
	//          哪怕建号晚于账期起点，期初（0）也是可信的，不算未覆盖；
	//       b) 一条流水都没有、但余额不为 0 ⇒ 这笔钱的来源完全没被记账，必须判未覆盖。
	//   - 消费流水：这个只能从本功能上线时开始记（历史消费只在 usage_logs 里，
	//     没有对应的余额变动流水）。所以如果账期内确实有消费、却找不到任何
	//     消费类流水，就必须判定为**未覆盖**。
	//
	// 反面教材（2026-10-14 在克隆库上实测到的）：user=2 在 2026-10 真实消费 38.69，
	// 但当时流水表里一条消费记录都没有。老逻辑只看「余额流水」的起点，
	// 于是给出 coverage_complete=true，而账单上「本期消费」显示 0.00 —— 用户会被误导。
	switch {
	case earliest != nil:
		statement.BalanceCoverageComplete = !earliest.After(start) || signupGranted
	case currentBalance != 0:
		// 有钱却没有任何流水：来历不明
		statement.BalanceCoverageComplete = false
	default:
		statement.BalanceCoverageComplete = true
	}
	statement.ConsumeCoverageComplete = requests == 0 ||
		(consumeEarliest != nil && !consumeEarliest.After(start))
	statement.CoverageComplete = statement.BalanceCoverageComplete && statement.ConsumeCoverageComplete

	return statement, nil
}

// Breakdown 按维度拆分账期内的消费。
func (s *BalanceLedgerService) Breakdown(ctx context.Context, userID int64, dimension string, start, end time.Time) ([]BillBreakdownRow, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("balance ledger service is not configured")
	}
	switch dimension {
	case BillDimensionModel, BillDimensionAPIKey, BillDimensionGroup, BillDimensionDayModel:
	default:
		return nil, fmt.Errorf("不支持的拆分维度：%s", dimension)
	}
	return s.repo.Breakdown(ctx, userID, dimension, start, end)
}

// RunningBills 流水账单：把 (北京时间自然日 × 模型) 的用量聚合成带编号的账单行。
//
// 编号确定性生成（GenerateBillNo），同一天同一模型恒定；状态按「账单是否已随自然日闭合」判定：
// 历史日 = settled（已结算），当天 = running（实时累计中）。行按日期倒序（最新在前），日内按金额降序。
func (s *BalanceLedgerService) RunningBills(ctx context.Context, userID int64, start, end time.Time) ([]BillRecord, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("balance ledger service is not configured")
	}
	rows, err := s.repo.Breakdown(ctx, userID, BillDimensionDayModel, start, end)
	if err != nil {
		return nil, err
	}

	today := time.Now().In(billingLocation).Format("2006-01-02")
	records := make([]BillRecord, 0, len(rows))
	for _, row := range rows {
		day := row.Key
		periodStart, err := ParseBillingTime(day+" 00:00:00")
		if err != nil {
			return nil, fmt.Errorf("解析流水账单周期起点 %q：%w", day, err)
		}
		records = append(records, BillRecord{
			BillNo:              GenerateBillNo(day, row.Label),
			Day:                 day,
			PeriodStart:         periodStart.Format(time.RFC3339),
			PeriodEnd:           periodStart.AddDate(0, 0, 1).Format(time.RFC3339),
			Model:               row.Label,
			Requests:            row.Requests,
			InputTokens:         row.InputTokens,
			OutputTokens:        row.OutputTokens,
			CacheCreationTokens: row.CacheCreationTokens,
			CacheReadTokens:     row.CacheReadTokens,
			ActualCost:          roundLedgerAmount(row.ActualCost),
			Status:              statusForDay(day, today),
			StatusLabel:         statusLabelForDay(day, today),
		})
	}

	// 日期倒序（最新在前）；Breakdown 已保证日内按金额降序，倒转整体顺序即可保持组内次序。
	for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
		records[i], records[j] = records[j], records[i]
	}
	return records, nil
}

func statusForDay(day, today string) string {
	if day == today {
		return BillRecordStatusRunning
	}
	return BillRecordStatusSettled
}

func statusLabelForDay(day, today string) string {
	if day == today {
		return "实时累计中"
	}
	return "已结算"
}

// ResolveBillingPeriod 把 period / start_time / end_time 参数解析成账期区间。
//
// period 支持 "2026-10"（自然月）与 "2026-10-14"（自然日）；留空表示「本月」。
// 显式传入 start_time / end_time 时以它为准（end_time 视为闭区间右端点，内部转成开区间）。
func ResolveBillingPeriod(period, startTime, endTime string, now time.Time) (time.Time, time.Time, string, error) {
	now = now.In(billingLocation)

	if strings.TrimSpace(startTime) != "" || strings.TrimSpace(endTime) != "" {
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, billingLocation)
		end := start.AddDate(0, 1, 0)
		if strings.TrimSpace(startTime) != "" {
			parsed, err := ParseBillingTime(startTime)
			if err != nil {
				return time.Time{}, time.Time{}, "", fmt.Errorf("start_time 参数无效：%w", err)
			}
			start = parsed
		}
		if strings.TrimSpace(endTime) != "" {
			parsed, err := ParseBillingTime(endTime)
			if err != nil {
				return time.Time{}, time.Time{}, "", fmt.Errorf("end_time 参数无效：%w", err)
			}
			end = parsed
			// 只给了日期（无时间部分）时按「当天 23:59:59」理解，等价于次日零点开区间。
			if isDateOnly(endTime) {
				end = parsed.AddDate(0, 0, 1)
			}
		}
		if !end.After(start) {
			return time.Time{}, time.Time{}, "", fmt.Errorf("end_time 必须晚于 start_time")
		}
		label := start.In(billingLocation).Format("2006-01-02") + " ~ " +
			end.Add(-time.Nanosecond).In(billingLocation).Format("2006-01-02")
		return start, end, label, nil
	}

	period = strings.TrimSpace(period)
	if period == "" {
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, billingLocation)
		return start, start.AddDate(0, 1, 0), start.Format("2006-01"), nil
	}

	if len(period) == len("2006-01") {
		parsed, err := time.ParseInLocation("2006-01", period, billingLocation)
		if err == nil {
			return parsed, parsed.AddDate(0, 1, 0), parsed.Format("2006-01"), nil
		}
	}
	if len(period) == len("2006-01-02") {
		parsed, err := time.ParseInLocation("2006-01-02", period, billingLocation)
		if err == nil {
			return parsed, parsed.AddDate(0, 0, 1), parsed.Format("2006-01-02"), nil
		}
	}
	return time.Time{}, time.Time{}, "", fmt.Errorf("period 参数无效（应为 2026-10 或 2026-10-14）：%s", period)
}

// ParseBillingTime 解析账单接口的时间参数。不带时区信息时按北京时间解释。
func ParseBillingTime(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, errors.New("empty time value")
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if parsed, err := time.ParseInLocation(layout, value, billingLocation); err == nil {
			return parsed, nil
		}
	}
	if parsed, err := time.ParseInLocation("2006-01-02", value, billingLocation); err == nil {
		return parsed, nil
	}
	// Unix 秒
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
		return time.Unix(seconds, 0), nil
	}
	return time.Time{}, fmt.Errorf("无法解析时间：%s", value)
}

func isDateOnly(value string) bool {
	value = strings.TrimSpace(value)
	return len(value) == len("2006-01-02") && strings.Count(value, "-") == 2 && !strings.ContainsAny(value, ":Tt ")
}

// roundLedgerAmount 把金额收敛到 8 位小数，避免浮点累加出现 1e-15 级别的脏尾。
// 命名避开同包 payment_stats.go 里已有的 roundAmount（那个按分舍入，语义不同）。
func roundLedgerAmount(value float64) float64 {
	return math.Round(value*1e8) / 1e8
}
