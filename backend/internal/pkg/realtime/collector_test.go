package realtime

import (
	"testing"
	"time"
)

func TestCollectorSnapshotAggregatesWindow(t *testing.T) {
	collector := NewCollector()
	now := time.Now()

	collector.Record(Sample{At: now.Add(-30 * time.Second), Requests: 2, Tokens: 300, BytesIn: 100, BytesOut: 900, Latency: 120 * time.Millisecond})
	collector.Record(Sample{At: now.Add(-10 * time.Second), Requests: 1, Tokens: 150, BytesIn: 50, BytesOut: 400, Latency: 80 * time.Millisecond, Error: true})

	snap := collector.Snapshot(5 * time.Minute)

	if snap.WindowReqs != 3 {
		t.Fatalf("WindowRequests = %d, want 3", snap.WindowReqs)
	}
	if snap.WindowTokens != 450 {
		t.Fatalf("WindowTokens = %d, want 450", snap.WindowTokens)
	}
	if snap.BytesInTotal != 150 || snap.BytesOutTotal != 1300 {
		t.Fatalf("bytes = %d/%d, want 150/1300", snap.BytesInTotal, snap.BytesOutTotal)
	}
	if snap.RPM != 3 {
		t.Fatalf("RPM = %v, want 3 (最近 60 秒口径)", snap.RPM)
	}
	if snap.TPM != 450 {
		t.Fatalf("TPM = %v, want 450", snap.TPM)
	}
	// 2 个请求里 1 个错误。
	if snap.ErrorRate != 1.0/3.0 {
		t.Fatalf("ErrorRate = %v, want 1/3", snap.ErrorRate)
	}
	if snap.SampleSize != 2 || snap.P50Ms == 0 || snap.MaxMs != 120 {
		t.Fatalf("latency = p50 %d max %d samples %d, want 非零 p50 / max 120 / 2 samples",
			snap.P50Ms, snap.MaxMs, snap.SampleSize)
	}
	if len(snap.Series) != 30 {
		t.Fatalf("Series len = %d, want 30 (300s / 10s)", len(snap.Series))
	}
}

func TestCollectorPercentilesAndMax(t *testing.T) {
	collector := NewCollector()
	now := time.Now()
	for i := 1; i <= 100; i++ {
		collector.Record(Sample{At: now, Requests: 1, Latency: time.Duration(i) * time.Millisecond})
	}

	snap := collector.Snapshot(time.Minute)

	if snap.SampleSize != 100 {
		t.Fatalf("SampleSize = %d, want 100", snap.SampleSize)
	}
	if snap.P50Ms < 48 || snap.P50Ms > 52 {
		t.Fatalf("P50 = %d, want ~50", snap.P50Ms)
	}
	if snap.P95Ms < 93 || snap.P95Ms > 97 {
		t.Fatalf("P95 = %d, want ~95", snap.P95Ms)
	}
	if snap.P99Ms < 97 || snap.P99Ms > 100 {
		t.Fatalf("P99 = %d, want ~99", snap.P99Ms)
	}
	if snap.MaxMs != 100 {
		t.Fatalf("MaxMs = %d, want 100", snap.MaxMs)
	}
	if snap.P50Ms > snap.P95Ms || snap.P95Ms > snap.P99Ms {
		t.Fatalf("分位必须单调：p50 %d / p95 %d / p99 %d", snap.P50Ms, snap.P95Ms, snap.P99Ms)
	}
}

func TestCollectorDropsSamplesOutsideWindow(t *testing.T) {
	collector := NewCollector()
	now := time.Now()
	// 400 秒前：超出 300 秒环形桶容量，必须被丢弃（桶位已被覆盖）。
	collector.Record(Sample{At: now.Add(-400 * time.Second), Requests: 5, Tokens: 5000})
	collector.Record(Sample{At: now, Requests: 1, Tokens: 10})

	snap := collector.Snapshot(5 * time.Minute)

	if snap.WindowReqs != 1 || snap.WindowTokens != 10 {
		t.Fatalf("过期样本未被丢弃: requests=%d tokens=%d", snap.WindowReqs, snap.WindowTokens)
	}
}

func TestCollectorInFlightAndConnectionsClamp(t *testing.T) {
	collector := NewCollector()

	collector.InFlightAdd(1)
	collector.InFlightAdd(1)
	collector.InFlightAdd(-1)
	if got := collector.Snapshot(time.Minute).InFlight; got != 1 {
		t.Fatalf("InFlight = %d, want 1", got)
	}

	collector.ConnectionsAdd(2)
	collector.ConnectionsAdd(-1)
	if got := collector.Snapshot(time.Minute).Connections; got != 1 {
		t.Fatalf("Connections = %d, want 1", got)
	}
	// 计数到负值时归零，避免前端展示 -1。
	collector.ConnectionsAdd(-5)
	if got := collector.Snapshot(time.Minute).Connections; got != 0 {
		t.Fatalf("Connections = %d, want 0（负值应归零）", got)
	}
}

func TestCollectorAddTokensIgnoresNonPositive(t *testing.T) {
	collector := NewCollector()
	collector.AddTokens(time.Now(), 0)
	collector.AddTokens(time.Now(), -10)
	if got := collector.Snapshot(time.Minute).WindowTokens; got != 0 {
		t.Fatalf("WindowTokens = %d, want 0", got)
	}
	collector.AddTokens(time.Now(), 42)
	if got := collector.Snapshot(time.Minute).WindowTokens; got != 42 {
		t.Fatalf("WindowTokens = %d, want 42", got)
	}
}

func TestCollectorNilReceiverIsSafe(t *testing.T) {
	var collector *Collector
	collector.Record(Sample{At: time.Now(), Requests: 1})
	collector.AddTokens(time.Now(), 10)
	collector.InFlightAdd(1)
	collector.ConnectionsAdd(1)

	snap := collector.Snapshot(time.Minute)
	if snap.WindowReqs != 0 {
		t.Fatalf("nil collector 应返回空快照，得到 requests=%d", snap.WindowReqs)
	}
}

func TestCollectorTTFTPercentiles(t *testing.T) {
	collector := NewCollector()
	now := time.Now()
	for i := 1; i <= 100; i++ {
		collector.AddTTFT(now, int64(i))
	}
	// 0 与负值必须被忽略：非流式请求没有 TTFT，不能把它算成「0ms 首字」。
	collector.AddTTFT(now, 0)
	collector.AddTTFT(now, -5)

	snap := collector.Snapshot(time.Minute)

	if snap.TTFTSampleSize != 100 {
		t.Fatalf("TTFTSampleSize = %d, want 100", snap.TTFTSampleSize)
	}
	if snap.TTFTP50Ms < 48 || snap.TTFTP50Ms > 52 {
		t.Fatalf("TTFT P50 = %d, want ~50", snap.TTFTP50Ms)
	}
	if snap.TTFTP95Ms < 93 || snap.TTFTP95Ms > 97 {
		t.Fatalf("TTFT P95 = %d, want ~95", snap.TTFTP95Ms)
	}
	if snap.TTFTP99Ms < 97 || snap.TTFTP99Ms > 100 {
		t.Fatalf("TTFT P99 = %d, want ~99", snap.TTFTP99Ms)
	}
	if snap.TTFTMaxMs != 100 {
		t.Fatalf("TTFTMax = %d, want 100", snap.TTFTMaxMs)
	}
	// TTFT 与整条请求耗时是两个独立口径：这里没有 Record 任何请求样本。
	if snap.SampleSize != 0 || snap.P50Ms != 0 {
		t.Fatalf("请求耗时样本应为空，got samples=%d p50=%d", snap.SampleSize, snap.P50Ms)
	}
}

func TestCollectorTTFTEmptyWindow(t *testing.T) {
	collector := NewCollector()
	// 只有慢请求、没有首字时延：TTFT 分位应为 0，而不是退化成请求耗时。
	collector.Record(Sample{At: time.Now(), Requests: 1, Latency: 45 * time.Second})

	snap := collector.Snapshot(time.Minute)

	if snap.TTFTSampleSize != 0 || snap.TTFTP99Ms != 0 || snap.TTFTMaxMs != 0 {
		t.Fatalf("无 TTFT 样本时应全为 0，got size=%d p99=%d max=%d",
			snap.TTFTSampleSize, snap.TTFTP99Ms, snap.TTFTMaxMs)
	}
	if snap.P99Ms <= 0 {
		t.Fatalf("请求耗时 p99 应仍可用，got %d", snap.P99Ms)
	}
}
