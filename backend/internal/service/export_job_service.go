// 导出记录服务：把每次导出的产物落盘归档、提供列表/下载/删除，并做过期惰性回收。
//
// 存储布局（EXPORT_STORAGE_DIR，默认 /app/data/exports，位于应用数据卷）：
//
//	<baseDir>/u<user_id>/<unixnano>_<文件名>
//
// 文件路径完全由服务端构造，不接受任何客户端输入参与拼接（无路径穿越面）。
package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	infraerrors "github.com/smarttoken-foundry/stf/internal/pkg/errors"
	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
)

// ErrExportExpired 表示导出产物已过期或已不存在（含已被清理）。
var ErrExportExpired = infraerrors.NotFound("EXPORT_EXPIRED", "导出文件已过期或不存在，请重新导出")

const (
	exportDefaultBaseDir  = "/app/data/exports"
	exportRetention       = 7 * 24 * time.Hour
	exportMaxContentBytes = 64 << 20 // 64MB 护栏：超出直接拒导，防止磁盘被打爆
)

// ExportJobService 编排导出归档的落盘与生命周期。
type ExportJobService struct {
	repo    ExportJobRepository
	baseDir string
}

// NewExportJobService 构造导出记录服务。存储根目录可用 EXPORT_STORAGE_DIR 覆盖（测试用）。
func NewExportJobService(repo ExportJobRepository) *ExportJobService {
	baseDir := strings.TrimSpace(os.Getenv("EXPORT_STORAGE_DIR"))
	if baseDir == "" {
		baseDir = exportDefaultBaseDir
	}
	return &ExportJobService{repo: repo, baseDir: baseDir}
}

// BaseDir 返回导出根目录（供健康检查/诊断）。
func (s *ExportJobService) BaseDir() string {
	if s == nil {
		return ""
	}
	return s.baseDir
}

// Archive 归档一次导出：写文件 + 落记录。
//
// 失败语义：写文件失败或落库失败都返回错误，调用方据此决定是否告警；
// 但**下载本身不应被归档失败阻断**（由 handler 侧 best-effort 调用）。
func (s *ExportJobService) Archive(ctx context.Context, userID int64, kind, fileName string, content []byte, rowCount int64, params map[string]string) (*ExportJob, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("export job service is not configured")
	}
	if userID <= 0 {
		return nil, errors.New("export archive requires a positive user id")
	}
	if len(content) > exportMaxContentBytes {
		return nil, fmt.Errorf("导出内容过大（%d 字节），请缩小范围后重试", len(content))
	}

	name := sanitizeExportFileName(fileName)
	storagePath := filepath.Join(fmt.Sprintf("u%d", userID), fmt.Sprintf("%d_%s", time.Now().UnixNano(), name))
	abs := filepath.Join(s.baseDir, storagePath)

	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		return nil, fmt.Errorf("create export dir: %w", err)
	}
	if err := os.WriteFile(abs, content, 0o640); err != nil {
		return nil, fmt.Errorf("write export file: %w", err)
	}

	now := time.Now()
	job := &ExportJob{
		UserID:      userID,
		Kind:        kind,
		KindLabel:   ExportKindLabel(kind),
		FileName:    name,
		FileSize:    int64(len(content)),
		RowCount:    rowCount,
		Params:      params,
		StoragePath: storagePath,
		Status:      "done",
		CreatedAt:   now,
		ExpiresAt:   now.Add(exportRetention),
	}
	if err := s.repo.Create(ctx, job); err != nil {
		// 记录失败不允许留孤儿文件
		_ = os.Remove(abs)
		return nil, fmt.Errorf("record export job: %w", err)
	}
	return job, nil
}

// List 返回用户的导出记录（分页，时间倒序），并顺带惰性回收该用户的过期产物。
// 回收失败不阻塞列表 —— 残留文件由下一次列表/归档继续尝试清理。
func (s *ExportJobService) List(ctx context.Context, userID int64, page, pageSize int) ([]ExportJob, int64, error) {
	if s == nil || s.repo == nil {
		return nil, 0, errors.New("export job service is not configured")
	}
	s.sweepExpired(ctx, userID)
	offset := (page - 1) * pageSize
	return s.repo.ListByUser(ctx, userID, offset, pageSize)
}

func (s *ExportJobService) sweepExpired(ctx context.Context, userID int64) {
	expired, err := s.repo.ListExpiredByUser(ctx, userID, time.Now())
	if err != nil {
		logger.LegacyPrintf("service.export_job", "sweep expired exports failed: user_id=%d err=%v", userID, err)
		return
	}
	for _, job := range expired {
		_ = os.Remove(filepath.Join(s.baseDir, job.StoragePath))
		if err := s.repo.DeleteByID(ctx, job.ID); err != nil {
			logger.LegacyPrintf("service.export_job", "delete expired export record failed: id=%d err=%v", job.ID, err)
		}
	}
}

// Open 校验归属与有效期，返回可下载的绝对路径。
func (s *ExportJobService) Open(ctx context.Context, userID, id int64) (*ExportJob, string, error) {
	if s == nil || s.repo == nil {
		return nil, "", errors.New("export job service is not configured")
	}
	job, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return nil, "", err
	}
	if job.UserID != userID {
		// 与「不存在」同样处理，避免探测他人导出记录的存在性
		return nil, "", ErrExportExpired
	}
	if time.Now().After(job.ExpiresAt) {
		return nil, "", ErrExportExpired
	}
	abs := filepath.Join(s.baseDir, job.StoragePath)
	if _, err := os.Stat(abs); err != nil {
		return nil, "", ErrExportExpired
	}
	return job, abs, nil
}

// Delete 删除一条导出记录及其产物（仅限本人）。
func (s *ExportJobService) Delete(ctx context.Context, userID, id int64) error {
	if s == nil || s.repo == nil {
		return errors.New("export job service is not configured")
	}
	job, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if job.UserID != userID {
		return ErrExportExpired
	}
	if err := s.repo.DeleteByID(ctx, id); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.baseDir, job.StoragePath))
	return nil
}

// sanitizeExportFileName 收敛文件名：只保留基名并剔除路径分隔与控制字符。
// 保留中文，因为导出文件名本身是中文的（如「对账单_2026-09.csv」）。
func sanitizeExportFileName(name string) string {
	name = filepath.Base(strings.TrimSpace(name))
	replacer := strings.NewReplacer("/", "_", "\\", "_", "\x00", "", "\n", "", "\r", "")
	name = replacer.Replace(name)
	if name == "" || name == "." {
		name = "export.csv"
	}
	return name
}
