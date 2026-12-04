//go:build unit

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/smarttoken-foundry/stf/internal/service"
	"github.com/stretchr/testify/require"
)

var (
	usageLogStaticInsertShapeRe = regexp.MustCompile(`(?s)INSERT INTO usage_logs \((.*?)\) VALUES \((.*?)\)`)
	usageLogPlaceholderRe       = regexp.MustCompile(`\$(\d+)`)
)

// newSQLCapturingMock 返回把实际下发 SQL 记录到 captured 的 sqlmock；语句一律视为匹配，
// 参数仍由 WithArgs 校验。
func newSQLCapturingMock(t *testing.T, captured *[]string) (*sql.DB, sqlmock.Sqlmock) {
	t.Helper()
	matcher := sqlmock.QueryMatcherFunc(func(_, actualSQL string) error {
		*captured = append(*captured, actualSQL)
		return nil
	})
	db, mock, err := sqlmock.New(sqlmock.QueryMatcherOption(matcher))
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return db, mock
}

// requireStaticInsertMatchesArgTypes 断言手写的 INSERT：列清单长度与 VALUES 占位符数量
// 都等于 usageLogInsertArgTypes，且占位符恰为 $1..$N 各出现一次。
func requireStaticInsertMatchesArgTypes(t *testing.T, query string) {
	t.Helper()
	m := usageLogStaticInsertShapeRe.FindStringSubmatch(query)
	require.Len(t, m, 3, "unrecognised INSERT shape:\n%s", query)

	want := len(usageLogInsertArgTypes)
	columns := 0
	for _, col := range strings.Split(m[1], ",") {
		if strings.TrimSpace(col) != "" {
			columns++
		}
	}
	require.Equal(t, want, columns, "INSERT column list must match usageLogInsertArgTypes")

	seen := make(map[int]struct{}, want)
	for _, ph := range usageLogPlaceholderRe.FindAllStringSubmatch(m[2], -1) {
		n, err := strconv.Atoi(ph[1])
		require.NoError(t, err)
		_, dup := seen[n]
		require.False(t, dup, "duplicate placeholder $%d", n)
		seen[n] = struct{}{}
	}
	require.Len(t, seen, want, "VALUES placeholder count must match usageLogInsertArgTypes")
	for i := 1; i <= want; i++ {
		_, ok := seen[i]
		require.True(t, ok, "missing placeholder $%d", i)
	}
}

// TestUsageLogStaticInsertShape_PlaceholdersMatchArgTypes 覆盖两条不经占位符生成器、
// 直接手写 $1..$N 的 INSERT 路径，防止加列后漏补占位符只在集成测试才暴露。
func TestUsageLogStaticInsertShape_PlaceholdersMatchArgTypes(t *testing.T) {
	upstreamRequestID := "20260902080329-oneapi"
	log := &service.UsageLog{
		UserID:            1,
		APIKeyID:          2,
		AccountID:         3,
		RequestID:         "client:insert-shape",
		UpstreamRequestID: &upstreamRequestID,
		Model:             "claude-3",
		InputTokens:       10,
		CreatedAt:         time.Date(2026, 9, 2, 12, 0, 0, 0, time.UTC),
	}
	prepared := prepareUsageLogInsert(log)
	args := anySliceToDriverValues(prepared.args)

	t.Run("createSingle", func(t *testing.T) {
		var captured []string
		db, mock := newSQLCapturingMock(t, &captured)
		repo := &usageLogRepository{sql: db}

		mock.ExpectQuery("INSERT INTO usage_logs").
			WithArgs(args...).
			WillReturnRows(sqlmock.NewRows([]string{"id", "created_at"}).AddRow(int64(1), log.CreatedAt))

		inserted, err := repo.Create(context.Background(), log)
		require.NoError(t, err)
		require.True(t, inserted)
		require.NoError(t, mock.ExpectationsWereMet())
		require.Len(t, captured, 1)
		requireStaticInsertMatchesArgTypes(t, captured[0])
	})

	t.Run("execUsageLogInsertNoResult", func(t *testing.T) {
		var captured []string
		db, mock := newSQLCapturingMock(t, &captured)

		mock.ExpectExec("INSERT INTO usage_logs").
			WithArgs(args...).
			WillReturnResult(sqlmock.NewResult(0, 1))

		require.NoError(t, execUsageLogInsertNoResult(context.Background(), db, prepared))
		require.NoError(t, mock.ExpectationsWereMet())
		require.Len(t, captured, 1)
		requireStaticInsertMatchesArgTypes(t, captured[0])
	})
}

// TestPrepareUsageLogInsert_UpstreamRequestIDArgWiring 把 upstream_request_id 钉在
// session_id 之前，与参数类型表保持同位；缺失时落 NULL 而不是空串。
func TestPrepareUsageLogInsert_UpstreamRequestIDArgWiring(t *testing.T) {
	upstreamRequestID := "req_upstream_123"
	prepared := prepareUsageLogInsert(&service.UsageLog{
		UserID:            1,
		APIKeyID:          2,
		RequestID:         "client:wiring",
		Model:             "gpt-5",
		UpstreamRequestID: &upstreamRequestID,
		CreatedAt:         time.Now().UTC(),
	})
	require.Len(t, prepared.args, len(usageLogInsertArgTypes))

	idx := len(prepared.args) - 4
	arg, ok := prepared.args[idx].(sql.NullString)
	require.True(t, ok, "upstream_request_id arg should be sql.NullString, got %T", prepared.args[idx])
	require.True(t, arg.Valid)
	require.Equal(t, upstreamRequestID, arg.String)
	require.Equal(t, "text", usageLogInsertArgTypes[idx])

	absent := prepareUsageLogInsert(&service.UsageLog{UserID: 1, APIKeyID: 2, RequestID: "client:absent", Model: "gpt-5", CreatedAt: time.Now().UTC()})
	nullArg, ok := absent.args[idx].(sql.NullString)
	require.True(t, ok)
	require.False(t, nullArg.Valid, "absent upstream request id must be NULL")

	require.Contains(t, usageLogSelectColumns, "upstream_request_id")
}

// usageLogInsertColumns 从实际下发的 INSERT 语句里解析列名清单。
// 断言用「查出来的下标」而不是硬编码常数：加列后位置会漂移，硬编码的断言必然
// 需要人肉跟进（而没人会跟进），查出来的下标则永远对着当前语句说话。
func usageLogInsertColumns(t *testing.T, query string) []string {
	t.Helper()
	m := usageLogStaticInsertShapeRe.FindStringSubmatch(query)
	require.Len(t, m, 3, "unrecognised INSERT shape:\n%s", query)
	columns := make([]string, 0, 64)
	for _, col := range strings.Split(m[1], ",") {
		if trimmed := strings.TrimSpace(col); trimmed != "" {
			columns = append(columns, trimmed)
		}
	}
	return columns
}

func usageLogInsertColumnIndex(t *testing.T, query, column string) int {
	t.Helper()
	idx := -1
	for i, col := range usageLogInsertColumns(t, query) {
		if col == column {
			require.Equal(t, -1, idx, "duplicate column %s in INSERT", column)
			idx = i
		}
	}
	require.NotEqual(t, -1, idx, "column %s missing from INSERT", column)
	return idx
}

// TestPrepareUsageLogInsert_VideoBillingParamsArgWiring 把 video_billing_params 钉在
// 视频计费三列（video_count / video_resolution / video_duration_seconds）之后，
// 与参数类型表同位；值为 jsonb 字符串，缺省落 NULL——不能落 '{}'，
// 因为 '{}' 表示「有留档但内容为空」，与「非视频请求」在下游无法区分。
func TestPrepareUsageLogInsert_VideoBillingParamsArgWiring(t *testing.T) {
	audit := &service.VideoBillingAudit{
		RequestedResolution:      "1080p",
		BilledResolution:         "1080p",
		ResolutionSource:         service.VideoResolutionSourceRequest,
		TierLabel:                "1080p+video",
		RequestedDurationSeconds: 11,
		HasVideoInput:            true,
		Ratio:                    "16:9",
	}
	log := &service.UsageLog{
		UserID:             1,
		APIKeyID:           2,
		RequestID:          "client:video-billing-params",
		Model:              "cdance2.0-0807",
		VideoCount:         1,
		VideoBillingParams: audit,
		CreatedAt:          time.Now().UTC(),
	}

	prepared := prepareUsageLogInsert(log)
	require.Len(t, prepared.args, len(usageLogInsertArgTypes))

	var captured []string
	db, mock := newSQLCapturingMock(t, &captured)
	mock.ExpectExec("INSERT INTO usage_logs").
		WithArgs(anySliceToDriverValues(prepared.args)...).
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, execUsageLogInsertNoResult(context.Background(), db, prepared))
	require.NoError(t, mock.ExpectationsWereMet())
	require.Len(t, captured, 1)

	columns := usageLogInsertColumns(t, captured[0])
	idx := usageLogInsertColumnIndex(t, captured[0], "video_billing_params")
	require.Equal(t, "jsonb", usageLogInsertArgTypes[idx])
	require.Equal(t,
		[]string{"video_count", "video_resolution", "video_duration_seconds", "video_billing_params"},
		columns[idx-3:idx+1],
		"video_billing_params 必须紧跟视频计费另三列，参数表同位")

	payload, ok := prepared.args[idx].(string)
	require.True(t, ok, "video_billing_params arg should be JSON string, got %T", prepared.args[idx])
	var roundTrip service.VideoBillingAudit
	require.NoError(t, json.Unmarshal([]byte(payload), &roundTrip))
	require.Equal(t, *audit, roundTrip)
	require.NotNil(t, videoBillingAuditFromNullJSON(sql.NullString{String: payload, Valid: true}), "留档必须能读回")

	absent := prepareUsageLogInsert(&service.UsageLog{
		UserID: 1, APIKeyID: 2, RequestID: "client:no-video", Model: "gpt-5", CreatedAt: time.Now().UTC(),
	})
	require.Nil(t, absent.args[idx], "非视频请求的留档必须是 NULL")
	require.Nil(t, videoBillingAuditFromNullJSON(sql.NullString{}), "NULL 留档读回必须是 nil")
	require.Contains(t, usageLogSelectColumns, "video_billing_params")
}
