package repository

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
)

// TestUsageLogRepositoryGetUsagePeakTrendWithUsageFilters 覆盖「按桶取峰」的新查询：
//   - SQL 走 filtered → per_minute / events / running / concurrency_minute 的链路；
//   - 返回值按 (date, peak_rpm, peak_tpm, peak_concurrency) 四列扫描；
//   - 不加筛选时参数只有 start/end 两个。
func TestUsageLogRepositoryGetUsagePeakTrendWithUsageFilters(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}

	start := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	mock.ExpectQuery("WITH filtered AS").
		WithArgs(start, end).
		WillReturnRows(sqlmock.NewRows([]string{"date", "peak_rpm", "peak_tpm", "peak_concurrency"}).
			AddRow("2026-09-20", int64(14), int64(465420), int64(6)).
			AddRow("2026-09-21", int64(8), int64(1353106), int64(5)))

	got, err := repo.GetUsagePeakTrendWithUsageFilters(context.Background(), start, end, "day", UsageLogFilters{})
	require.NoError(t, err)
	require.Equal(t, []usagestats.UsagePeakTrendPoint{
		{Date: "2026-09-20", PeakRPM: 14, PeakTPM: 465420, PeakConcurrency: 6},
		{Date: "2026-09-21", PeakRPM: 8, PeakTPM: 1353106, PeakConcurrency: 5},
	}, got)
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestUsageLogRepositoryGetUsagePeakTrendAppliesFilters 确认筛选条件被带进同一条 WHERE：
// 用户/模型筛选会各自占一个占位符（$3 起），且并发与分钟聚合共用同一个 filtered CTE。
func TestUsageLogRepositoryGetUsagePeakTrendAppliesFilters(t *testing.T) {
	db, mock := newSQLMock(t)
	repo := &usageLogRepository{sql: db}

	start := time.Date(2026, 9, 20, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)

	mock.ExpectQuery("WITH filtered AS").
		WithArgs(start, end, int64(9), "glm-5.3-flash").
		WillReturnRows(sqlmock.NewRows([]string{"date", "peak_rpm", "peak_tpm", "peak_concurrency"}))

	got, err := repo.GetUsagePeakTrendWithUsageFilters(context.Background(), start, end, "hour", UsageLogFilters{
		UserID: 9,
		Model:  "glm-5.3-flash",
	})
	require.NoError(t, err)
	require.Empty(t, got)
	require.NoError(t, mock.ExpectationsWereMet())
}
