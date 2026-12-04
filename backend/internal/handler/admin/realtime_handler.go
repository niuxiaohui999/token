package admin

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/smarttoken-foundry/stf/internal/pkg/realtime"
	"github.com/smarttoken-foundry/stf/internal/pkg/response"
	"github.com/smarttoken-foundry/stf/internal/pkg/usagestats"
	"github.com/smarttoken-foundry/stf/internal/service"
)

// RealtimeHandler 提供管理员仪表盘的实时运行态数据。
//
// 这里刻意做成单一的 overview 接口：仪表盘的四个窗口轮询频率一致（5 秒），
// 拆成四个接口只会把四次握手放大到同一时刻，没有收益。
type RealtimeHandler struct {
	queries   service.RealtimeQueriesRepository
	dashboard *service.DashboardService
}

// NewRealtimeHandler 创建实时看板 handler。
func NewRealtimeHandler(queries service.RealtimeQueriesRepository, dashboard *service.DashboardService) *RealtimeHandler {
	return &RealtimeHandler{queries: queries, dashboard: dashboard}
}

// realtimeOverviewResponse 是仪表盘实时区的一次性响应。
type realtimeOverviewResponse struct {
	Metrics     realtime.Snapshot                       `json:"metrics"`
	RecentUsage []service.RecentUsageRow                `json:"recent_usage"`
	UserRanking *usagestats.UserSpendingRankingResponse `json:"user_ranking"`
	ServerTime  time.Time                               `json:"server_time"`
}

// GetOverview 返回实时指标 + 滚动使用记录 + 24 小时用户用量排名。
func (h *RealtimeHandler) GetOverview(c *gin.Context) {
	windowSeconds := clampQueryInt(c.Query("window"), 300, 30, 300)
	rankingHours := clampQueryInt(c.Query("hours"), 24, 1, 720)
	limit := clampQueryInt(c.Query("limit"), 12, 1, 50)

	now := time.Now()
	resp := realtimeOverviewResponse{
		Metrics:    realtime.Default().Snapshot(time.Duration(windowSeconds) * time.Second),
		ServerTime: now,
	}

	if h.queries != nil {
		rows, err := h.queries.ListRecentUsage(c.Request.Context(), limit)
		if err != nil {
			// 滚动窗口失败不应让整个仪表盘报错：指标和排名仍然可用。
			c.Header("X-Realtime-Recent-Usage", "unavailable")
		} else {
			resp.RecentUsage = rows
		}
	}

	if h.dashboard != nil {
		ranking, err := h.dashboard.GetUserSpendingRanking(c.Request.Context(),
			now.Add(-time.Duration(rankingHours)*time.Hour), now, limit)
		if err != nil {
			c.Header("X-Realtime-Ranking", "unavailable")
		} else {
			resp.UserRanking = ranking
		}
	}

	response.Success(c, resp)
}

// clampQueryInt 解析正整数查询参数并夹到 [min, max]。
func clampQueryInt(raw string, fallback, min, max int) int {
	if raw == "" {
		return fallback
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}
