// Package realtime 采集进程级的实时运行指标（RPM / TPM / 并发 / 流量 / 延迟分位）。
//
// 设计取舍：
//   - 只做观测，不参与任何业务判定，失败也只影响展示。
//   - 分钟级滑窗用「1 秒桶」环形数组，读写都是一次内存遍历，不落库、不进 Redis，
//     避免把高频指标写进主库（仪表盘 5 秒轮询一次，落库会立刻成为热点）。
//   - 分位数保留原始样本而不是直方图：线上 API 请求量级是「每分钟几十到几千」，
//     保留样本的排序成本远低于直方图带来的精度损失。
//   - 进程重启后指标清零，这是实时指标的应有语义，不做持久化。
package realtime

import (
	"math"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// bucketCount 是环形桶数量（秒）。5 分钟足够覆盖 p99 这类需要样本量的分位，
	// 又不至于把内存与遍历成本推高。
	bucketCount = 300
	// maxSamplesPerBucket 是单桶保留的延迟样本上限。单秒超过 2000 个样本时
	// 按固定间隔抽样，保证分位数仍然稳定，同时避免极端流量下切片无限增长。
	maxSamplesPerBucket = 2000
)

// bucket 是一个 1 秒的统计槽。
type bucket struct {
	second   int64
	requests int64
	tokens   int64
	bytesIn  int64
	bytesOut int64
	// errors 记录 5xx 与网关错误码，供概览展示。
	errors  int64
	samples []int32 // 毫秒；超出上限后按步长抽样
	seen    int64   // 该桶实际记录到的延迟样本数，用于抽样步长
	// ttft 是首 token 时延样本（毫秒）。全量请求的耗时被流式输出拖长，
	// 反映不了「模型多久开口」，所以分位单独按 TTFT 统计。
	ttft     []int32
	ttftSeen int64
}

// appendSample 追加一个毫秒样本，超过单桶上限时按蓄水池方式折半保留。
//
// 折半而不是丢弃尾部：保留整体分布形状，p95/p99 才不会因为丢样本而偏移。
func appendSample(list []int32, ms int32, seen *int64) []int32 {
	*seen++
	if len(list) < maxSamplesPerBucket {
		return append(list, ms)
	}
	for i := 0; i < len(list)/2; i++ {
		list[i] = list[i*2]
	}
	list = list[:len(list)/2]
	return append(list, ms)
}

// Sample 是一次请求的实时样本。
type Sample struct {
	At       time.Time
	Requests int64
	Tokens   int64
	BytesIn  int64
	BytesOut int64
	Error    bool
	// Latency 为 0 表示不参与分位统计（例如静态资源）。
	Latency time.Duration
}

// Collector 是进程级实时指标收集器。
type Collector struct {
	mu      sync.Mutex
	buckets [bucketCount]bucket
	inFlght atomic.Int64
	conns   atomic.Int64
	started time.Time
}

// NewCollector 创建收集器。
func NewCollector() *Collector {
	return &Collector{started: time.Now()}
}

//nolint:gochecknoglobals // 进程级单例：指标天然是全局的，且避免把依赖穿过整条调用链。
var defaultCollector = NewCollector()

// Default 返回进程级默认收集器。所有埋点与查询都指向它。
func Default() *Collector { return defaultCollector }

// SetDefault 仅用于测试替换。
func SetDefault(c *Collector) { defaultCollector = c }

func (c *Collector) bucketFor(second int64) *bucket {
	b := &c.buckets[second%bucketCount]
	if b.second != second {
		*b = bucket{second: second}
	}
	return b
}

// Record 记录一次请求样本。
func (c *Collector) Record(s Sample) {
	if c == nil {
		return
	}
	sec := s.At.Unix()
	if s.At.IsZero() {
		sec = time.Now().Unix()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.bucketFor(sec)
	b.requests += s.Requests
	b.tokens += s.Tokens
	b.bytesIn += s.BytesIn
	b.bytesOut += s.BytesOut
	if s.Error {
		b.errors++
	}
	if s.Latency > 0 {
		ms := int32(s.Latency / time.Millisecond)
		if ms < 0 {
			ms = 0
		}
		b.samples = appendSample(b.samples, ms, &b.seen)
	}
}

// AddTokens 单独累加 token（记账是异步的，无法与请求样本对齐到同一时刻）。
func (c *Collector) AddTokens(at time.Time, tokens int64) {
	if c == nil || tokens <= 0 {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bucketFor(at.Unix()).tokens += tokens
}

// AddTTFT 单独累加一次首 token 时延（毫秒）。
//
// 为什么不用 Record 里的 Latency：那条链路记的是请求总耗时，流式响应的整个
// 输出过程会把它拉到几十秒，既看不出模型快慢，也会让 p99 长期挂在告警阈值上。
// TTFT 只来自记账链路（异步，几秒延迟可以接受），非流式请求不产生该样本。
func (c *Collector) AddTTFT(at time.Time, ms int64) {
	if c == nil || ms <= 0 {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	if ms > math.MaxInt32 {
		ms = math.MaxInt32
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	b := c.bucketFor(at.Unix())
	b.ttft = appendSample(b.ttft, int32(ms), &b.ttftSeen)
}

// InFlightAdd 调整当前并发请求数（进入 +1、结束 -1）。
func (c *Collector) InFlightAdd(delta int64) {
	if c == nil {
		return
	}
	c.inFlght.Add(delta)
}

// SetConnections 由 http.Server 的 ConnState 回调写入实时 TCP 连接数。
func (c *Collector) SetConnections(n int64) {
	if c == nil {
		return
	}
	c.conns.Store(n)
}

// ConnectionsAdd 以增量方式调整连接数（New +1 / Closed、Hijacked -1）。
func (c *Collector) ConnectionsAdd(delta int64) {
	if c == nil {
		return
	}
	if n := c.conns.Add(delta); n < 0 {
		// 连接计数理论上不会为负；出现负值说明初始状态没对齐（例如进程启动前
		// 已有连接），直接归零避免前端展示 -3 这种明显错误。
		c.conns.Store(0)
	}
}

// Point 是序列上的一个点，供前端画迷你趋势。
type Point struct {
	At       int64   `json:"at"` // Unix 秒
	Requests int64   `json:"requests"`
	Tokens   int64   `json:"tokens"`
	BytesIn  int64   `json:"bytes_in"`
	BytesOut int64   `json:"bytes_out"`
	Errors   int64   `json:"errors"`
	RPM      float64 `json:"rpm"`
	TPM      float64 `json:"tpm"`
}

// Snapshot 是某一时刻的实时运行态。
type Snapshot struct {
	CollectedAt   time.Time `json:"collected_at"`
	WindowSeconds int       `json:"window_seconds"`

	// 最近 60 秒口径的实时速率。
	RPM          float64 `json:"rpm"`
	TPM          float64 `json:"tpm"`
	WindowTokens int64   `json:"window_tokens"`
	WindowReqs   int64   `json:"window_requests"`

	InFlight    int64 `json:"in_flight"`
	Connections int64 `json:"connections"`

	BytesInPerSec  float64 `json:"bytes_in_per_sec"`
	BytesOutPerSec float64 `json:"bytes_out_per_sec"`
	BytesInTotal   int64   `json:"bytes_in_total"`
	BytesOutTotal  int64   `json:"bytes_out_total"`

	P50Ms int64 `json:"p50_ms"`
	P95Ms int64 `json:"p95_ms"`
	P99Ms int64 `json:"p99_ms"`
	// MaxMs 是窗口内最慢一次，便于判断长尾是否被 SSE 正常拉长。
	MaxMs      int64   `json:"max_ms"`
	SampleSize int     `json:"sample_size"`
	ErrorRate  float64 `json:"error_rate"`

	// 首 token 时延（TTFT）分位。与上面的 P50Ms/P95Ms/P99Ms 是两个口径：
	// 后者是整个请求的耗时，前者才是用户真正感知的「模型多久开始回话」。
	TTFTP50Ms      int64 `json:"ttft_p50_ms"`
	TTFTP95Ms      int64 `json:"ttft_p95_ms"`
	TTFTP99Ms      int64 `json:"ttft_p99_ms"`
	TTFTMaxMs      int64 `json:"ttft_max_ms"`
	TTFTSampleSize int   `json:"ttft_sample_size"`

	// Series 是按 10 秒聚合的最近 30 个点（5 分钟），用于迷你趋势线。
	Series []Point `json:"series"`
}

// percentile 取已排序样本的分位值（最近秩法，样本为空返回 0）。
func percentile(sorted []int32, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return int64(sorted[idx])
}

// Snapshot 汇总最近 window 内的指标。window 超过 300 秒会被截断。
func (c *Collector) Snapshot(window time.Duration) Snapshot {
	if c == nil {
		return Snapshot{CollectedAt: time.Now()}
	}
	if window <= 0 || window > bucketCount*time.Second {
		window = bucketCount * time.Second
	}
	windowSeconds := int(window / time.Second)

	now := time.Now()
	nowSec := now.Unix()
	from := nowSec - int64(windowSeconds) + 1

	var (
		reqs, tokens, in, out, errs int64
		mReqs, mTokens              int64
		samples                     []int32
		ttfts                       []int32
	)
	minuteFrom := nowSec - 59

	c.mu.Lock()
	// 收集样本时按 10 秒分桶，顺带产出序列。
	const seriesStep = 10
	seriesLen := windowSeconds / seriesStep
	if seriesLen <= 0 {
		seriesLen = 1
	}
	series := make([]Point, seriesLen)
	for i := range series {
		series[i].At = from + int64(i*seriesStep)
	}
	for sec := from; sec <= nowSec; sec++ {
		b := &c.buckets[sec%bucketCount]
		if b.second != sec {
			continue
		}
		reqs += b.requests
		tokens += b.tokens
		in += b.bytesIn
		out += b.bytesOut
		errs += b.errors
		samples = append(samples, b.samples...)
		ttfts = append(ttfts, b.ttft...)
		if sec >= minuteFrom {
			mReqs += b.requests
			mTokens += b.tokens
		}
		idx := int((sec - from) / seriesStep)
		if idx >= 0 && idx < len(series) {
			p := &series[idx]
			p.Requests += b.requests
			p.Tokens += b.tokens
			p.BytesIn += b.bytesIn
			p.BytesOut += b.bytesOut
			p.Errors += b.errors
		}
	}
	c.mu.Unlock()

	// 每个点换算成「每分钟」速率，便于和前端的 RPM/TPM 同轴比较。
	for i := range series {
		series[i].RPM = float64(series[i].Requests) * 60 / seriesStep
		series[i].TPM = float64(series[i].Tokens) * 60 / seriesStep
	}

	sort.Slice(samples, func(i, j int) bool { return samples[i] < samples[j] })
	sort.Slice(ttfts, func(i, j int) bool { return ttfts[i] < ttfts[j] })

	snap := Snapshot{
		CollectedAt:   now,
		WindowSeconds: windowSeconds,
		WindowTokens:  tokens,
		WindowReqs:    reqs,
		InFlight:      c.inFlght.Load(),
		Connections:   c.conns.Load(),
		BytesInTotal:  in,
		BytesOutTotal: out,
		P50Ms:         percentile(samples, 0.50),
		P95Ms:         percentile(samples, 0.95),
		P99Ms:         percentile(samples, 0.99),
		SampleSize:    len(samples),

		TTFTP50Ms:      percentile(ttfts, 0.50),
		TTFTP95Ms:      percentile(ttfts, 0.95),
		TTFTP99Ms:      percentile(ttfts, 0.99),
		TTFTSampleSize: len(ttfts),

		Series: series,
	}
	if len(samples) > 0 {
		snap.MaxMs = int64(samples[len(samples)-1])
	}
	if len(ttfts) > 0 {
		snap.TTFTMaxMs = int64(ttfts[len(ttfts)-1])
	}
	if windowSeconds > 0 {
		snap.BytesInPerSec = float64(in) / float64(windowSeconds)
		snap.BytesOutPerSec = float64(out) / float64(windowSeconds)
	}
	// RPM/TPM 固定用最近 60 秒，别让窗口长度污染「每分钟」的语义。
	if windowSeconds >= 60 {
		snap.RPM = float64(mReqs)
		snap.TPM = float64(mTokens)
	} else {
		snap.RPM = float64(reqs) * 60 / float64(windowSeconds)
		snap.TPM = float64(tokens) * 60 / float64(windowSeconds)
	}
	if reqs > 0 {
		snap.ErrorRate = float64(errs) / float64(reqs)
	}
	return snap
}
