package middleware

import (
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/smarttoken-foundry/stf/internal/pkg/realtime"
)

// isMeteredPath 只统计 API 流量。
//
// 原因：仪表盘自身每 5 秒轮询一次，前端静态资源还有大量缓存命中，
// 把它们算进 RPM / 延迟分位会让数据失去意义——尤其 /admin 面板的轮询，
// 一个开着的标签页就是 12 次/分钟，足以把 RPM 抬高一个量级。
func isMeteredPath(path string) bool {
	if strings.HasPrefix(path, "/api/v1/admin/") {
		return false
	}
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/v1/")
}

// requestBytes 估算入站字节。
//
// Content-Length 缺失（chunked、部分 2xx 客户端）时退化为 0，而不是去读 body：
// 读 body 会破坏网关对请求体的原样转发。
func requestBytes(c *gin.Context) int64 {
	if c == nil || c.Request == nil {
		return 0
	}
	if c.Request.ContentLength > 0 {
		return c.Request.ContentLength
	}
	return 0
}

// RealtimeMetrics 采集实时运行指标（RPM / 延迟分位 / 流量 / 并发）。
//
// 只做观测：任何异常都不得影响请求本身，因此不返回错误、不中断链路。
// token 数不在这里采集——它来自异步记账（RecordUsage），由那条链路单独累加。
func RealtimeMetrics() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !isMeteredPath(c.Request.URL.Path) {
			c.Next()
			return
		}

		collector := realtime.Default()
		start := time.Now()
		collector.InFlightAdd(1)

		c.Next()

		collector.InFlightAdd(-1)

		status := c.Writer.Status()
		// gin 在未写出响应时 Size() 返回 -1。
		out := c.Writer.Size()
		if out < 0 {
			out = 0
		}
		collector.Record(realtime.Sample{
			At:       start,
			Requests: 1,
			BytesIn:  requestBytes(c),
			BytesOut: int64(out),
			Error:    status >= http.StatusInternalServerError,
			Latency:  time.Since(start),
		})
	}
}

// RealtimeConnState 返回 http.Server.ConnState 回调，用于统计实时 TCP 连接数。
//
// Active / Idle / New 都算「已建立」，Closed / Hijacked 递减。
// 用 atomic 计数而非 map，避免在连接高频抖动时引入锁竞争。
func RealtimeConnState() func(net.Conn, http.ConnState) {
	collector := realtime.Default()
	return func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			collector.ConnectionsAdd(1)
		case http.StateClosed, http.StateHijacked:
			collector.ConnectionsAdd(-1)
		}
	}
}
