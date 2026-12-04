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

// 代理商钱包（迁移 247）：把代理商余额拆成「自己充值的（可分配）」与「名下用户充值的（仅统计）」。
//
// 用户口径（2026-10-12）：代理商能给名下用户分配的，**只有他自己充值的部分**——
// users.agent_allocatable_balance 是唯一的分配限额依据。
//
// 三类金额事件（都会写 agent_wallet_ledger 流水）：
//   - 代理商自己充值成功（支付履约）        → 可分配池 +X、自己充值累计 +X
//   - 名下属用户自己充值成功（支付履约）    → 代理商 balance +X、名下用户充值累计 +X（**不进可分配池**）
//   - 代理商给子用户充值 / 扣回             → 从可分配池扣减 / 按净分配额退回
var (
	// ErrAgentAllocatableInsufficient 可分配余额不足：代理商自己充值的那部分已经分配完，
	// 不能再给子用户充值（本文件的核心限额）。错误信息里带可用额，便于前端原样提示。
	ErrAgentAllocatableInsufficient = errors.New("agent allocatable balance insufficient")
	// ErrSubUserNotOwned 目标用户不是该代理商的子用户（越权或已解绑）。
	ErrSubUserNotOwned = errors.New("user is not a sub user of this agent")
)

// AgentWallet 代理商钱包汇总。
//
//   - Balance            当前可用余额（含名下用户充值计入的部分）
//   - AllocatableBalance 可分配余额 = 自己充值中尚未分配出去的部分（**分配限额的唯一依据**）
//   - SelfRechargeTotal  自己充值累计
//   - UserRechargeTotal  名下用户充值累计（仅统计，不能再分配出去）
//   - AllocatedTotal     已分配出去的部分 = SelfRechargeTotal − AllocatableBalance
type AgentWallet struct {
	Balance            float64 `json:"balance"`
	AllocatableBalance float64 `json:"allocatable_balance"`
	SelfRechargeTotal  float64 `json:"self_recharge_total"`
	UserRechargeTotal  float64 `json:"user_recharge_total"`
	AllocatedTotal     float64 `json:"allocated_total"`
}

// AgentWalletLedgerRow 钱包流水一行。
// Kind 取值见下方 AgentWalletKind* 常量；UserEmail 为对手方（自己充值时即代理商本人邮箱）。
type AgentWalletLedgerRow struct {
	ID               int64     `json:"id"`
	Kind             string    `json:"kind"`
	Amount           float64   `json:"amount"`
	AllocatableAfter float64   `json:"allocatable_after"`
	UserID           int64     `json:"user_id"`
	UserEmail        string    `json:"user_email"`
	Note             string    `json:"note"`
	CreatedAt        time.Time `json:"created_at"`
}

// 钱包流水类型（与前端映射文案一一对应）。
const (
	AgentWalletKindSelfRecharge = "self_recharge"
	AgentWalletKindUserRecharge = "user_recharge"
	AgentWalletKindAllocate     = "allocate"
	AgentWalletKindReclaim      = "reclaim"
)

// GetAgentWallet 读代理商钱包汇总（不存在或非代理商 → ErrAgentNotFound）。
func (r *AgentRepository) GetAgentWallet(ctx context.Context, agentID int64) (*AgentWallet, error) {
	if r == nil || r.db == nil {
		return nil, errors.New("nil agent repository")
	}
	var w AgentWallet
	err := r.db.QueryRowContext(ctx, `
		SELECT balance, agent_allocatable_balance, agent_recharge_total, agent_user_recharge_total
		FROM users
		WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL`, agentID).
		Scan(&w.Balance, &w.AllocatableBalance, &w.SelfRechargeTotal, &w.UserRechargeTotal)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrAgentNotFound
	}
	if err != nil {
		return nil, err
	}
	if allocated := w.SelfRechargeTotal - w.AllocatableBalance; allocated > 0 {
		w.AllocatedTotal = allocated
	}
	return &w, nil
}

// ListAgentWalletLedger 钱包流水分页（倒序）。
func (r *AgentRepository) ListAgentWalletLedger(ctx context.Context, agentID int64, page, pageSize int) ([]AgentWalletLedgerRow, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, errors.New("nil agent repository")
	}
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 200 {
		pageSize = 20
	}
	var total int64
	if err := r.db.QueryRowContext(ctx,
		`SELECT count(*) FROM agent_wallet_ledger WHERE agent_id = $1`, agentID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT l.id, l.kind, l.amount, l.allocatable_after, coalesce(l.user_id, 0),
		       coalesce(u.email, ''), coalesce(l.note, ''), l.created_at
		FROM agent_wallet_ledger l
		LEFT JOIN users u ON u.id = l.user_id
		WHERE l.agent_id = $1
		ORDER BY l.id DESC
		LIMIT $2 OFFSET $3`, agentID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	out := make([]AgentWalletLedgerRow, 0, pageSize)
	for rows.Next() {
		var it AgentWalletLedgerRow
		if err := rows.Scan(&it.ID, &it.Kind, &it.Amount, &it.AllocatableAfter,
			&it.UserID, &it.UserEmail, &it.Note, &it.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, it)
	}
	return out, total, rows.Err()
}

// AdjustSubUserFromAgentWallet 代理商给名下子用户充值/扣减余额（**唯一**允许代理商动子用户余额的路径）。
//
// operation 与管理员接口一致：add | subtract | set。语义：
//   - delta > 0（充值/上调）：必须 delta ≤ 可分配余额，并从池里扣掉 delta；
//   - delta < 0（扣减/下调）：按**该子用户的历史净分配额**封顶退回池子 ——
//     只退"当初确实从池里出过的钱"，避免把不受池约束的历史余额（如新模型上线前的超额充值）
//     扣回时凭空变成可分配额度；
//   - delta == 0：只落库不动账。
//
// 全程单事务 + 行锁（子用户行先锁、代理商行后锁，固定顺序避免死锁）；
// 子用户余额不允许为负（靠 UPDATE 的 balance + $ == 0 谓词兜住）。
// 返回值是操作后的可分配余额，供调用方回显。
func (r *AgentRepository) AdjustSubUserFromAgentWallet(ctx context.Context, agentID, subUserID int64, operation string, amount float64, notes string) (float64, error) {
	if r == nil || r.db == nil {
		return 0, errors.New("nil agent repository")
	}
	if agentID <= 0 || subUserID <= 0 {
		return 0, errors.New("invalid agent or sub user id")
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount < 0 {
		return 0, fmt.Errorf("invalid amount: %v", amount)
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	// ① 锁子用户行（同时做属主校验）
	var (
		subBalance float64
		ownerID    sql.NullInt64
	)
	err = tx.QueryRowContext(ctx, `
		SELECT balance, parent_agent_id FROM users
		WHERE id = $1 AND deleted_at IS NULL
		FOR UPDATE`, subUserID).Scan(&subBalance, &ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, service.ErrUserNotFound
	}
	if err != nil {
		return 0, err
	}
	if !ownerID.Valid || ownerID.Int64 != agentID {
		return 0, ErrSubUserNotOwned
	}

	// ② 锁代理商行（可分配余额）
	var allocatable float64
	err = tx.QueryRowContext(ctx, `
		SELECT agent_allocatable_balance FROM users
		WHERE id = $1 AND role = 'agent' AND deleted_at IS NULL
		FOR UPDATE`, agentID).Scan(&allocatable)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrAgentNotFound
	}
	if err != nil {
		return 0, err
	}

	// ③ 计算目标差额
	var delta float64
	switch strings.ToLower(strings.TrimSpace(operation)) {
	case "add":
		delta = amount
	case "subtract":
		delta = -amount
	case "set":
		delta = amount - subBalance
	default:
		return 0, fmt.Errorf("unsupported balance operation: %q", operation)
	}

	// ④ 钱的进出（可分配池）
	var (
		ledgerKind string
		ledgerAmt  float64
		nextAlloc  = allocatable
	)
	if delta > 0 {
		if delta-allocatable > 1e-9 { // 浮点容差：1e-9 远小于任何真实金额
			return 0, fmt.Errorf("%w (available %.2f, requested %.2f)", ErrAgentAllocatableInsufficient, allocatable, delta)
		}
		nextAlloc = allocatable - delta
		ledgerKind, ledgerAmt = AgentWalletKindAllocate, delta
	} else if delta < 0 {
		// 退回封顶：该子用户在此代理商处的历史净分配额
		var netAllocated float64
		if err := tx.QueryRowContext(ctx, `
			SELECT COALESCE(SUM(CASE WHEN kind = 'allocate' THEN amount
			                         WHEN kind = 'reclaim' THEN -amount ELSE 0 END), 0)
			FROM agent_wallet_ledger
			WHERE agent_id = $1 AND user_id = $2`, agentID, subUserID).Scan(&netAllocated); err != nil {
			return 0, err
		}
		reclaim := math.Min(-delta, math.Max(netAllocated, 0))
		if reclaim > 0 {
			nextAlloc = allocatable + reclaim
			ledgerKind, ledgerAmt = AgentWalletKindReclaim, reclaim
		}
	}

	// ⑤ 落用户余额（不许为负）
	var subUserBalanceAfter float64
	if delta != 0 {
		err := tx.QueryRowContext(ctx, `
			UPDATE users SET balance = balance + $1, updated_at = NOW()
			WHERE id = $2 AND deleted_at IS NULL AND balance + $1 >= 0
			RETURNING balance`, delta, subUserID).Scan(&subUserBalanceAfter)
		if errors.Is(err, sql.ErrNoRows) {
			// 直接返回哨兵（service.ErrBalanceNegative 是 infraerrors.BadRequest，
			// 包一层会破坏类型断言，故不包装）。
			return 0, service.ErrBalanceNegative
		}
		if err != nil {
			return 0, err
		}
	}

	// ⑥ 落可分配池
	if nextAlloc != allocatable {
		if _, err := tx.ExecContext(ctx, `
			UPDATE users SET agent_allocatable_balance = $1, updated_at = NOW()
			WHERE id = $2`, nextAlloc, agentID); err != nil {
			return 0, err
		}
	}

	// ⑦ 流水
	if ledgerKind != "" && ledgerAmt > 0 {
		note := strings.TrimSpace(notes)
		if note == "" {
			if ledgerKind == AgentWalletKindAllocate {
				note = "代理商给名下用户充值"
			} else {
				note = "扣回名下用户余额，按净分配额退回可分配池"
			}
		}
		var agentLedgerID int64
		if err := tx.QueryRowContext(ctx, `
			INSERT INTO agent_wallet_ledger (agent_id, user_id, kind, amount, allocatable_after, note)
			VALUES ($1, $2, $3, $4, $5, $6)
			RETURNING id`,
			agentID, subUserID, ledgerKind, ledgerAmt, nextAlloc, note).Scan(&agentLedgerID); err != nil {
			return 0, err
		}

		// 同事务写**子用户**的余额流水（账单）：代理商分配/扣回直接改的是子用户余额，
		// 以前只落在 agent_wallet_ledger 上，子用户在「我的账单」里看不到这笔钱的来去。
		userLedgerKind := service.BalanceLedgerKindAgentReclaim
		if ledgerKind == AgentWalletKindAllocate {
			userLedgerKind = service.BalanceLedgerKindAgentAllocate
		}
		balanceBefore := subUserBalanceAfter - delta
		if ledgerErr := RecordBalanceLedgerWithTx(ctx, tx, &service.BalanceLedgerEntry{
			UserID:        subUserID,
			Kind:          userLedgerKind,
			Amount:        delta,
			BalanceBefore: &balanceBefore,
			BalanceAfter:  &subUserBalanceAfter,
			RefType:       service.BalanceLedgerRefAgentWalletLedger,
			RefID:         fmt.Sprintf("%d", agentLedgerID),
			Note:          note,
		}); ledgerErr != nil {
			return 0, ledgerErr
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return nextAlloc, nil
}

// CreditAgentWalletFromPayment 支付履约入账（代理商钱包侧）。
//
// 按付款人的身份分两种：
//   - 付款人本身是代理商（role='agent'）→ 自己充值：可分配池 +X、自己充值累计 +X；
//     **不动 balance** —— 订单金额已由兑换码链路加进他的余额，这里只做分桶。
//   - 付款人是某代理商的子用户 → 名下用户充值：代理商 balance +X、名下用户充值累计 +X，
//     **不进可分配池**（那笔钱代理商不能再分配出去）。
//   - 无归属的普通用户 → 与代理商钱包无关，直接返回（不写流水）。
//
// 幂等：靠 uq_agent_wallet_ledger_order(kind, order_id) 部分唯一索引 ——
// 支付履约可能重放/重试，同一笔订单只会入账一次（重复调用静默返回 nil）。
func (r *AgentRepository) CreditAgentWalletFromPayment(ctx context.Context, payerUserID, orderID int64, amount float64) error {
	if r == nil || r.db == nil {
		return errors.New("nil agent repository")
	}
	if payerUserID <= 0 || orderID <= 0 {
		return errors.New("invalid payer user or order id")
	}
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		// 0 或负金额无可入账，直接跳过（不报错，避免卡住支付履约）。
		return nil
	}

	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	var (
		role     string
		parentID sql.NullInt64
	)
	err = tx.QueryRowContext(ctx, `
		SELECT coalesce(role, ''), parent_agent_id FROM users
		WHERE id = $1 AND deleted_at IS NULL`, payerUserID).Scan(&role, &parentID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // 用户已不存在：不入账
	}
	if err != nil {
		return err
	}

	var (
		agentID int64
		kind    string
	)
	switch {
	case role == service.RoleAgent:
		agentID, kind = payerUserID, AgentWalletKindSelfRecharge
	case parentID.Valid && parentID.Int64 > 0:
		agentID, kind = parentID.Int64, AgentWalletKindUserRecharge
	default:
		return nil // 平台直属用户：不进代理商钱包
	}

	// 锁代理商行并算出入账后的可分配余额
	var allocatable float64
	err = tx.QueryRowContext(ctx, `
		SELECT agent_allocatable_balance FROM users
		WHERE id = $1 AND deleted_at IS NULL
		FOR UPDATE`, agentID).Scan(&allocatable)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	nextAlloc := allocatable
	if kind == AgentWalletKindSelfRecharge {
		nextAlloc += amount
	}

	note := "代理商自己充值"
	if kind == AgentWalletKindUserRecharge {
		note = "名下属用户自己充值（计入余额，不计入可分配）"
	}

	// 幂等入账：唯一索引冲突即代表这笔订单已入过账
	var ledgerID int64
	err = tx.QueryRowContext(ctx, `
		INSERT INTO agent_wallet_ledger (agent_id, user_id, kind, amount, allocatable_after, order_id, note)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (kind, order_id) DO NOTHING
		RETURNING id`,
		agentID, payerUserID, kind, amount, nextAlloc, orderID, note).Scan(&ledgerID)
	if errors.Is(err, sql.ErrNoRows) {
		return tx.Commit() // 已入账过，幂等返回
	}
	if err != nil {
		return err
	}

	if kind == AgentWalletKindSelfRecharge {
		if _, err := tx.ExecContext(ctx, `
			UPDATE users
			SET agent_allocatable_balance = agent_allocatable_balance + $1,
			    agent_recharge_total = agent_recharge_total + $1,
			    updated_at = NOW()
			WHERE id = $2`, amount, agentID); err != nil {
			return err
		}
	} else {
		// 名下用户充值：代理商 balance 真实增加，必须同事务落余额流水。
		var agentBalanceAfter float64
		if err := tx.QueryRowContext(ctx, `
			UPDATE users
			SET balance = balance + $1,
			    agent_user_recharge_total = agent_user_recharge_total + $1,
			    updated_at = NOW()
			WHERE id = $2
			RETURNING balance`, amount, agentID).Scan(&agentBalanceAfter); err != nil {
			return err
		}
		balanceBefore := agentBalanceAfter - amount
		if ledgerErr := RecordBalanceLedgerWithTx(ctx, tx, &service.BalanceLedgerEntry{
			UserID:        agentID,
			Kind:          service.BalanceLedgerKindAgentUserRecharge,
			Category:      service.BalanceLedgerCategoryIncome,
			Amount:        amount,
			BalanceBefore: &balanceBefore,
			BalanceAfter:  &agentBalanceAfter,
			RefType:       service.BalanceLedgerRefPaymentOrder,
			RefID:         fmt.Sprintf("%d", orderID),
			Note:          "名下属用户充值入账",
		}); ledgerErr != nil {
			return ledgerErr
		}
	}

	return tx.Commit()
}
