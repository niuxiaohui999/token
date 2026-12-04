// 导出记录（export_jobs）的领域类型与仓储契约。
//
// 设计要点：
//   - 每次导出都归档（文件落数据卷、元数据落库），用户可在「导出记录」页回溯下载；
//   - 产物保留 7 天（ExpiresAt），过期后由服务层惰性回收（文件 + 记录一起删）；
//   - 仓储只负责元数据；文件读写由 service 层统一编排（仓储不做 IO）。
package service

import (
	"context"
	"time"
)

// 导出类型标识（export_jobs.kind）。
const (
	ExportKindStatement = "statement" // 对账单
	ExportKindLedger    = "ledger"    // 账户明细
	ExportKindBreakdown = "breakdown" // 消费拆分
	ExportKindBills     = "bills"     // 流水账单
)

// ExportKindLabel 返回导出类型的中文展示名。
func ExportKindLabel(kind string) string {
	switch kind {
	case ExportKindStatement:
		return "对账单"
	case ExportKindLedger:
		return "账户明细"
	case ExportKindBreakdown:
		return "消费拆分"
	case ExportKindBills:
		return "流水账单"
	default:
		return kind
	}
}

// ExportJob 是一次导出归档的元数据。
type ExportJob struct {
	ID          int64             `json:"id"`
	UserID      int64             `json:"-"`
	Kind        string            `json:"kind"`
	KindLabel   string            `json:"kind_label"`
	FileName    string            `json:"file_name"`
	FileSize    int64             `json:"file_size"`
	RowCount    int64             `json:"row_count"`
	Params      map[string]string `json:"params"`
	StoragePath string            `json:"-"`
	Status      string            `json:"status"`
	CreatedAt   time.Time         `json:"created_at"`
	ExpiresAt   time.Time         `json:"expires_at"`
}

// ExportJobRepository 是导出记录的仓储契约。
type ExportJobRepository interface {
	Create(ctx context.Context, job *ExportJob) error
	// ListByUser 按时间倒序分页返回用户的导出记录与总数。
	ListByUser(ctx context.Context, userID int64, offset, limit int) ([]ExportJob, int64, error)
	GetByID(ctx context.Context, id int64) (*ExportJob, error)
	DeleteByID(ctx context.Context, id int64) error
	// ListExpiredByUser 返回已过期的记录（供惰性回收）。
	ListExpiredByUser(ctx context.Context, userID int64, now time.Time) ([]ExportJob, error)
}
