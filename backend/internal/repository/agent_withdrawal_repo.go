package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/smarttoken-foundry/stf/internal/service"
)

// 代理商出款（迁移 262）：钱包闭环的「出」侧。
//
// 状态机（申请即扣余额）：
//
//	pending ──approve──▶ approved ──pay──▶ paid
//	      └──reject────▶ rejected（同事务退回余额 + 流水 withdrawal_refund）
//
// 金额语义：amount 恒为正数；「钱出方向」由 status 与流水 kind 表达。

var (
	// ErrAgentBalanceInsufficient 账户余额不足（出款申请被拒）。
	ErrAgentBalanceInsufficient = errors.New("agent balance insufficient")
	// ErrWithdrawalNotFound 出款单不存在。
	ErrWithdrawalNotFound = errors.New("agent withdrawal not found")
	// ErrWithdrawalBadStatus 出款单当前状态不允许该操作（如已驳回的单再审批）。
	ErrWithdrawalBadStatus = errors.New("agent withdrawal is not in a state that allows this operation")
)

// 出款单状态。
const (
	AgentWithdrawalPending  = "pending"
	AgentWithdrawalApproved = "approved"
	AgentWithdrawalRejected = "rejected"
	AgentWithdrawalPaid     = "paid"
)

// 钱包流水新增 kind（262，扩展 agent_wallet_ledger.kind 取值）。
const (
	AgentWalletKindWithdrawal       = "withdrawal"
	AgentWalletKindWithdrawalRefund = "withdrawal_refund"
)

// AgentWithdrawal 出款单一行。
type AgentWithdrawal struct {
	ID           int64      `json:"id"`
	AgentID      int64      `json:"agent_id"`
	AgentEmail   string     `json:"agent_email,omitempty"`
	AgentName    string     `json:"agent_name,omitempty"`
	Amount       float64    `json:"amount"`
	Note         string     `json:"note"`
	Status       string     `json:"status"`
	AppliedBy    *int64     `json:"applied_by,omitempty"`
	AppliedName  string     `json:"applied_name,omitempty"`
	AppliedAt    *time.Time `json:"applied_at,omitempty"`
	RejectReason string     `json:"reject_reason,omitempty"`
	PaidAt       *time.Time `json:"paid_at,omitempty"`
	PaidNote     string     `json:"paid_note,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
}

// AgentSettlement 月度结算汇总（0.6.76）。
//
// 口径（业务月按 UTC+8 切，见 handler 层解析）：
//   - SelfRecharge / SubUserRecharge / Allocated / Reclaimed：当月钱包流水按 kind 汇总；
//   - WithdrawalsPaid：当月进入 approved/paid 的出款金额（真金流出去的部分）；
//   - SubUserConsumeActual：子用户当月实际消费（usage_log.actual_cost 合计，用户实付口径）；
//   - SubUserConsumeCost：同口径平台成本（usage_log.total_cost 合计）；
//   - 余额三件：当前余额 / 可分配 / 累计充值（users 行现值，非月度增量）。
type AgentSettlement struct {
	Month                string  `json:"month"`
	SelfRecharge         float64 `json:"self_recharge"`
	SubUserRecharge      float64 `json:"sub_user_recharge"`
	Allocated            float64 `json:"allocated"`
	Reclaimed            float64 `json:"reclaimed"`
	WithdrawalsPaid      float64 `json:"withdrawals_paid"`
	SubUserConsumeActual float64 `json:"sub_user_consume_actual"`
	SubUserConsumeCost   float64 `json:"sub_user_consume_cost"`
	SubUserCount         int64   `json:"sub_user_count"`
	CurrentBalance       float64 `json:"current_balance"`
	CurrentAllocatable   float64 `json:"current_allocatable"`
	SelfRechargeTotal    float64 `json:"self_recharge_total"`
	UserRechargeTotal    float64 `json:"user_recharge_total"`
}

// AgentSettlementRow 结算单明细一行（流水与出款单按时间合并）。
type AgentSettlementRow struct {
	Kind   string    `json:"kind"` // 流水 kind（self_recharge/user_recharge/allocate/reclaim/withdrawal/withdrawal_refund）
	Time   time.Time `json:"time"`
	Party  string    `json:"party"` // 对手方邮箱（流水有 user_id 时），出款单为空
	Amount float64   `json:"amount"`
	Note   string    `json:"note"`
}

// RequestAgentWithdrawal 代理商发起出款申请：锁行校验余额 → 扣余额 → 落流水 → 建单，单事务。
// 返回创建后的出款单。
func (r *AgentRepository) RequestAgentWithdrawal(ctx context.Context, agentID int64, amount float64, note string) (*AgentWithdrawal, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	if agentID <= 0 {
		return nil, errors.New("invalid agent id")
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return nil, errors.New("invalid amount")
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		balance     float64
		allocatable float64
	)
	err = tx.QueryRowContext(ctx, `
		SELECT balance, agent_allocatable_balance FROM users
		WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL
		FOR UPDATE`, agentID).Scan(&balance, &allocatable)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	if amount-balance > 1e-9 { // 浮点容差与 AdjustSubUserFromAgentWallet 一致
		return nil, fmt.Errorf("%w (available %.2f, requested %.2f)", ErrAgentBalanceInsufficient, balance, amount)
	}

	// ① 扣余额（申请即扣：这笔钱从此锁定在出款单里，不能再消费或再申请）
	var balanceAfter float64
	if err := tx.QueryRowContext(ctx, `
		UPDATE users SET balance = balance - $1, updated_at = NOW()
		WHERE id = $2 AND balance - $1 >= 0
		RETURNING balance`, amount, agentID).Scan(&balanceAfter); err != nil {
		return nil, err
	}

	// ② 钱包流水（出款方向）
	note = strings.TrimSpace(note)
	if note == "" {
		note = "代理商出款申请"
	}
	var ledgerID int64
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO agent_wallet_ledger (agent_id, user_id, kind, amount, allocatable_after, note)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id`,
		agentID, agentID, AgentWalletKindWithdrawal, amount, allocatable, note).Scan(&ledgerID); err != nil {
		return nil, err
	}

	// ③ 同事务落子用户（代理商本人）余额流水，账单可见
	balanceBefore := balanceAfter + amount
	if err := RecordBalanceLedgerWithTx(ctx, tx, &service.BalanceLedgerEntry{
		UserID:        agentID,
		Kind:          service.BalanceLedgerKindAgentWithdrawal,
		Category:      service.BalanceLedgerCategoryExpense,
		Amount:        -amount,
		BalanceBefore: &balanceBefore,
		BalanceAfter:  &balanceAfter,
		RefType:       service.BalanceLedgerRefAgentWalletLedger,
		RefID:         fmt.Sprintf("%d", ledgerID),
		Note:          note,
	}); err != nil {
		return nil, err
	}

	// ④ 出款单
	var w AgentWithdrawal
	err = tx.QueryRowContext(ctx, `
		INSERT INTO agent_withdrawals (agent_id, amount, note, status)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`,
		agentID, amount, note, AgentWithdrawalPending).Scan(&w.ID, &w.CreatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetAgentWithdrawal(ctx, w.ID)
}

// GetAgentWithdrawal 按 id 取出款单（含代理商/审批人信息）。
func (r *AgentRepository) GetAgentWithdrawal(ctx context.Context, id int64) (*AgentWithdrawal, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	return scanAgentWithdrawal(r.db.QueryRowContext(ctx, agentWithdrawalSelectSQL, id))
}

const agentWithdrawalSelectSQL = `
	SELECT w.id, w.agent_id,
	       coalesce(a.email, ''), coalesce(nullif(a.username, ''), a.email),
	       w.amount, coalesce(w.note, ''), w.status,
	       w.applied_by, coalesce(p.username, coalesce(p.email, '')), w.applied_at,
	       coalesce(w.reject_reason, ''), w.paid_at, coalesce(w.paid_note, ''),
	       w.created_at
	FROM agent_withdrawals w
	LEFT JOIN users a ON a.id = w.agent_id
	LEFT JOIN users p ON p.id = w.applied_by
	WHERE w.id = $1`

func scanAgentWithdrawal(row *sql.Row) (*AgentWithdrawal, error) {
	var w AgentWithdrawal
	err := row.Scan(&w.ID, &w.AgentID, &w.AgentEmail, &w.AgentName,
		&w.Amount, &w.Note, &w.Status,
		&w.AppliedBy, &w.AppliedName, &w.AppliedAt,
		&w.RejectReason, &w.PaidAt, &w.PaidNote, &w.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrWithdrawalNotFound
	}
	if err != nil {
		return nil, err
	}
	return &w, nil
}

// ListAgentWithdrawals 代理商门户：自己的出款单分页（status 空 = 全部）。
func (r *AgentRepository) ListAgentWithdrawals(ctx context.Context, agentID int64, status string, page, pageSize int) ([]AgentWithdrawal, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("nil agent repository")
	}
	return r.listWithdrawals(ctx, agentID, status, page, pageSize)
}

// ListAdminAgentWithdrawals 管理端：出款单分页（status 空 = 全部；agentID>0 时只看该代理商）。
func (r *AgentRepository) ListAdminAgentWithdrawals(ctx context.Context, agentID int64, status string, page, pageSize int) ([]AgentWithdrawal, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("nil agent repository")
	}
	return r.listWithdrawals(ctx, agentID, status, page, pageSize)
}

func (r *AgentRepository) listWithdrawals(ctx context.Context, agentID int64, status string, page, pageSize int) ([]AgentWithdrawal, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	where := ""
	args := []any{}
	if agentID > 0 {
		where = "WHERE w.agent_id = $" + fmt.Sprint(len(args)+1)
		args = append(args, agentID)
	}
	if status != "" {
		if where != "" {
			where += " AND"
		} else {
			where = "WHERE"
		}
		where += " w.status = $" + fmt.Sprint(len(args)+1)
		args = append(args, status)
	}
	var total int64
	if err := r.db.QueryRowContext(ctx, "SELECT count(*) FROM agent_withdrawals w "+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, pageSize, (page-1)*pageSize)
	query := `
		SELECT w.id, w.agent_id,
		       coalesce(a.email, ''), coalesce(nullif(a.username, ''), a.email),
		       w.amount, coalesce(w.note, ''), w.status,
		       w.applied_by, coalesce(p.username, coalesce(p.email, '')), w.applied_at,
		       coalesce(w.reject_reason, ''), w.paid_at, coalesce(w.paid_note, ''),
		       w.created_at
		FROM agent_withdrawals w
		LEFT JOIN users a ON a.id = w.agent_id
		LEFT JOIN users p ON p.id = w.applied_by
		` + where + `
		ORDER BY w.id DESC
		LIMIT $` + fmt.Sprint(len(args)-1) + ` OFFSET $` + fmt.Sprint(len(args))
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentWithdrawal, 0, pageSize)
	for rows.Next() {
		var it AgentWithdrawal
		if err := rows.Scan(&it.ID, &it.AgentID, &it.AgentEmail, &it.AgentName,
			&it.Amount, &it.Note, &it.Status,
			&it.AppliedBy, &it.AppliedName, &it.AppliedAt,
			&it.RejectReason, &it.PaidAt, &it.PaidNote, &it.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// TransitionAgentWithdrawal 状态迁移（管理端审批）。
//
//   - target=approved：pending → approved（记审批人/时间）；
//   - target=rejected：pending → rejected，同事务退回余额 + 流水 withdrawal_refund；
//   - target=paid：approved → paid（记转账备注/时间）。
//
// 状态不匹配返回 ErrWithdrawalBadStatus（前端原样提示）。
func (r *AgentRepository) TransitionAgentWithdrawal(ctx context.Context, id, adminID int64, target, reason, paidNote string) (*AgentWithdrawal, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	if id <= 0 || adminID <= 0 {
		return nil, errors.New("invalid withdrawal or admin id")
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		curStatus string
		agentID   int64
		amount    float64
	)
	err = tx.QueryRowContext(ctx, `
		SELECT status, agent_id, amount FROM agent_withdrawals WHERE id = $1
		FOR UPDATE`, id).Scan(&curStatus, &agentID, &amount)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrWithdrawalNotFound
	}
	if err != nil {
		return nil, err
	}

	switch target {
	case AgentWithdrawalApproved:
		if curStatus != AgentWithdrawalPending {
			return nil, ErrWithdrawalBadStatus
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_withdrawals
			SET status = $1, applied_by = $2, applied_at = NOW(), updated_at = NOW()
			WHERE id = $3`, target, adminID, id); err != nil {
			return nil, err
		}
	case AgentWithdrawalRejected:
		if curStatus != AgentWithdrawalPending {
			return nil, ErrWithdrawalBadStatus
		}
		// 退回余额 + 流水（与申请同口径反向）
		var allocatable float64
		if err := tx.QueryRowContext(ctx, `
			SELECT agent_allocatable_balance FROM users
			WHERE id = $1 AND deleted_at IS NULL
			FOR UPDATE`, agentID).Scan(&allocatable); err != nil {
			return nil, err
		}
		var balanceAfter float64
		if err := tx.QueryRowContext(ctx, `
			UPDATE users SET balance = balance + $1, updated_at = NOW()
			WHERE id = $2
			RETURNING balance`, amount, agentID).Scan(&balanceAfter); err != nil {
			return nil, err
		}
		reason = strings.TrimSpace(reason)
		if reason == "" {
			reason = "出款申请驳回"
		}
		var ledgerID int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO agent_wallet_ledger (agent_id, user_id, kind, amount, allocatable_after, note)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id`,
			agentID, agentID, AgentWalletKindWithdrawalRefund, amount, allocatable,
			"出款 #"+fmt.Sprint(id)+" 驳回退回："+reason).Scan(&ledgerID); err != nil {
			return nil, err
		}
		balanceBefore := balanceAfter - amount
		if err := RecordBalanceLedgerWithTx(ctx, tx, &service.BalanceLedgerEntry{
			UserID:        agentID,
			Kind:          service.BalanceLedgerKindAgentWithdrawal,
			Category:      service.BalanceLedgerCategoryIncome,
			Amount:        amount,
			BalanceBefore: &balanceBefore,
			BalanceAfter:  &balanceAfter,
			RefType:       service.BalanceLedgerRefAgentWalletLedger,
			RefID:         fmt.Sprintf("%d", ledgerID),
			Note:          "出款驳回退回",
		}); err != nil {
			return nil, err
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_withdrawals
			SET status = $1, applied_by = $2, applied_at = NOW(),
			    reject_reason = $3, updated_at = NOW()
			WHERE id = $4`, target, adminID, reason, id); err != nil {
			return nil, err
		}
	case AgentWithdrawalPaid:
		if curStatus != AgentWithdrawalApproved {
			return nil, ErrWithdrawalBadStatus
		}
		if _, err := tx.ExecContext(ctx, `
			UPDATE agent_withdrawals
			SET status = $1, applied_by = COALESCE(applied_by, $2),
			    paid_at = NOW(), paid_note = $3, updated_at = NOW()
			WHERE id = $4`, target, adminID, strings.TrimSpace(paidNote), id); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported withdrawal target status: %q", target)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetAgentWithdrawal(ctx, id)
}

// GetAgentSettlement 月度结算汇总。month 格式 "YYYY-MM"，start/end 为该月在 UTC+8 的起止。
func (r *AgentRepository) GetAgentSettlement(ctx context.Context, agentID int64, start, end time.Time) (*AgentSettlement, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	if agentID <= 0 {
		return nil, errors.New("invalid agent id")
	}
	var s AgentSettlement
	// 当前余额现值
	if err := r.db.QueryRowContext(ctx, `
		SELECT balance, agent_allocatable_balance, agent_recharge_total, agent_user_recharge_total
		FROM users WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL`, agentID).
		Scan(&s.CurrentBalance, &s.CurrentAllocatable, &s.SelfRechargeTotal, &s.UserRechargeTotal); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrAgentNotFound
		}
		return nil, err
	}
	// 当月流水按 kind 汇总
	if err := r.db.QueryRowContext(ctx, `
		SELECT coalesce(sum(case when kind='self_recharge' then amount else 0 end),0),
		       coalesce(sum(case when kind='user_recharge' then amount else 0 end),0),
		       coalesce(sum(case when kind='allocate' then amount else 0 end),0),
		       coalesce(sum(case when kind='reclaim' then amount else 0 end),0)
		FROM agent_wallet_ledger
		WHERE agent_id = $1 AND created_at >= $2 AND created_at < $3`, agentID, start, end).
		Scan(&s.SelfRecharge, &s.SubUserRecharge, &s.Allocated, &s.Reclaimed); err != nil {
		return nil, err
	}
	// 当月已生效出款（approved 或 paid）
	if err := r.db.QueryRowContext(ctx, `
		SELECT coalesce(sum(amount),0)
		FROM agent_withdrawals
		WHERE agent_id = $1 AND status IN ('approved','paid')
		  AND applied_at >= $2 AND applied_at < $3`, agentID, start, end).
		Scan(&s.WithdrawalsPaid); err != nil {
		return nil, err
	}
	// 子用户当月消费（实付 / 成本）
	if err := r.db.QueryRowContext(ctx, `
		SELECT coalesce(sum(ul.actual_cost),0), coalesce(sum(ul.total_cost),0),
		       (SELECT count(*) FROM users u2
		        WHERE u2.parent_agent_id = $1 AND u2.deleted_at IS NULL)
		FROM usage_logs ul
		JOIN users u ON u.id = ul.user_id
		WHERE u.parent_agent_id = $1 AND u.deleted_at IS NULL
		  AND ul.created_at >= $2 AND ul.created_at < $3`, agentID, start, end).
		Scan(&s.SubUserConsumeActual, &s.SubUserConsumeCost, &s.SubUserCount); err != nil {
		return nil, err
	}
	return &s, nil
}

// ListAgentSettlementRows 结算单明细：当月钱包流水 + 出款单按时间合并。
func (r *AgentRepository) ListAgentSettlementRows(ctx context.Context, agentID int64, start, end time.Time) ([]AgentSettlementRow, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	if agentID <= 0 {
		return nil, errors.New("invalid agent id")
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT kind, ts, party, amount, note
		FROM (
			SELECT l.kind, l.created_at AS ts,
			       coalesce(u.email, '') AS party,
			       l.amount, coalesce(l.note, '') AS note
			FROM agent_wallet_ledger l
			LEFT JOIN users u ON u.id = l.user_id
			WHERE l.agent_id = $1 AND l.created_at >= $2 AND l.created_at < $3
			UNION ALL
			SELECT CASE w.status
			       WHEN 'pending' THEN 'withdrawal_pending'
			       ELSE 'withdrawal' END,
			       w.created_at, '', w.amount,
			       coalesce(w.note, '') || CASE WHEN coalesce(w.paid_note,'') <> '' THEN '（转账：' || w.paid_note || '）' ELSE '' END
			FROM agent_withdrawals w
			WHERE w.agent_id = $1 AND w.created_at >= $2 AND w.created_at < $3
		) t
		ORDER BY ts ASC, party ASC`, agentID, start, end)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := make([]AgentSettlementRow, 0, 64)
	for rows.Next() {
		var it AgentSettlementRow
		if err := rows.Scan(&it.Kind, &it.Time, &it.Party, &it.Amount, &it.Note); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}
