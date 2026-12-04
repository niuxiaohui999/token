package admin

import (
	"strconv"
	"strings"
	"time"

	"github.com/smarttoken-foundry/stf/internal/pkg/logger"
	"github.com/smarttoken-foundry/stf/internal/pkg/response"

	"github.com/gin-gonic/gin"
)

// GetProfitStats 利润看板：成本 / 销售 / 利润率，按时间、模型、上游账号三个维度。
// GET /api/v1/admin/profit/stats
// Query: start_date, end_date (YYYY-MM-DD，用户时区，默认近 7 天), timezone, limit (默认 50)
//
// 路由位于 /admin/profit（不在 /admin/dashboard 前缀下），auditor 作用域守卫
// 默认不放行 —— 上游成本与利润率属敏感财务数据，仅 admin 可见。
func (h *DashboardHandler) GetProfitStats(c *gin.Context) {
	startTime, endTime := parseTimeRange(c)
	limit := 50
	if v, err := strconv.Atoi(strings.TrimSpace(c.Query("limit"))); err == nil && v > 0 && v <= 500 {
		limit = v
	}

	overview, daily, byModel, byAccount, err := h.dashboardService.GetProfitStats(
		c.Request.Context(), startTime, endTime, limit,
	)
	if err != nil {
		logger.LegacyPrintf("admin.profit", "profit stats failed: %v", err)
		response.Error(c, 500, "Failed to get profit stats")
		return
	}

	// 与仪表盘 trend 一致：endTime 为「结束日期 +1 天」开区间，回显时减回。
	response.Success(c, gin.H{
		"overview":   overview,
		"daily":      daily,
		"by_model":   byModel,
		"by_account": byAccount,
		"start_date": startTime.Format("2006-01-02"),
		"end_date":   endTime.Add(-24 * time.Hour).Format("2006-01-02"),
	})
}
