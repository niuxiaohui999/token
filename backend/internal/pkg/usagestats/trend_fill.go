// 趋势序列的「空桶补全」：数据库只返回有数据的桶，图上缺几天就整段跳过；
// 这里按请求区间把缺失的时间桶以零值补回来（图表x轴完整、空档显示为无数据）。
//
// 口径：
//   - 时区固定 Asia/Shanghai —— 与 DB 侧 TO_CHAR(created_at) 的会话时区（compose TZ）一致，
//     保证补出来的 label 与真实行的 label 精确可并；
//   - 桶步长与 label 格式复刻 SQL 白名单：hour=YYYY-MM-DD HH24:00、day=YYYY-MM-DD、
//     week=IYYY-IW（ISO 周）、month=YYYY-MM；
//   - 区间为左闭右开 [startTime, endTime)，与查询一致；
//   - 兜底：生成上限 10000 桶（防御性，正常月/年区间远小于此）；区间外残余行原样保留。
package usagestats

import (
	"fmt"
	"sort"
	"time"
)

// trendGapLocation 与 DB 会话时区一致；容器无 tzdata 时退回固定 +8。
var trendGapLocation = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

const trendGapMaxBuckets = 10000

// FillTrendGaps 用零值补齐 [startTime, endTime) 内缺失的时间桶，返回按 date 升序的完整序列。
// granularity 取值 hour/day/week/month（与查询白名单一致），非法值按 day 处理。
func FillTrendGaps(points []TrendDataPoint, startTime, endTime time.Time, granularity string) []TrendDataPoint {
	if !endTime.After(startTime) {
		return points
	}

	byKey := make(map[string]TrendDataPoint, len(points))
	for _, p := range points {
		byKey[p.Date] = p
	}

	loc := trendGapLocation
	step, formatLabel := trendStepFor(granularity)
	cur := alignTrendBucketStart(startTime.In(loc), granularity)

	out := make([]TrendDataPoint, 0, len(points)+8)
	emitted := make(map[string]struct{}, len(points)+8)
	for cur.Before(endTime) && len(out) < trendGapMaxBuckets {
		label := formatLabel(cur)
		emitted[label] = struct{}{}
		if p, ok := byKey[label]; ok {
			out = append(out, p)
		} else {
			out = append(out, TrendDataPoint{Date: label})
		}
		cur = step(cur)
	}
	if len(out) >= trendGapMaxBuckets {
		// 区间异常时不做补全，原样返回（防御性，不把内存玩炸）
		return points
	}

	// 兜底：区间外残余行（时区边缘/越界数据）原样保留并保持全局有序
	var leftovers []TrendDataPoint
	for _, p := range points {
		if _, ok := emitted[p.Date]; !ok {
			leftovers = append(leftovers, p)
		}
	}
	if len(leftovers) > 0 {
		out = append(out, leftovers...)
		sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	}
	return out
}

// trendStepFor 返回步进函数与 label 格式化函数（与 SQL dateFormatWhitelist 对齐）。
func trendStepFor(granularity string) (func(time.Time) time.Time, func(time.Time) string) {
	switch granularity {
	case "hour":
		return func(t time.Time) time.Time { return t.Add(time.Hour) },
			func(t time.Time) string { return t.Format("2006-01-02 15:00") }
	case "week":
		return func(t time.Time) time.Time { return t.AddDate(0, 0, 7) },
			func(t time.Time) string {
				year, week := t.ISOWeek()
				return fmt.Sprintf("%04d-%02d", year, week)
			}
	case "month":
		return func(t time.Time) time.Time { return t.AddDate(0, 1, 0) },
			func(t time.Time) string { return t.Format("2006-01") }
	default: // day
		return func(t time.Time) time.Time { return t.AddDate(0, 0, 1) },
			func(t time.Time) string { return t.Format("2006-01-02") }
	}
}

// alignTrendBucketStart 把起点对齐到所在桶的边界（day/month 为当日/当月零点，week 为 ISO 周一，
// hour 为整点）。起点通常已是日界（handler 以用户时区算好），这里主要服务边缘场景。
func alignTrendBucketStart(t time.Time, granularity string) time.Time {
	switch granularity {
	case "hour":
		return t.Truncate(time.Hour)
	case "week":
		day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
		offset := (int(day.Weekday()) + 6) % 7 // 周一=0
		return day.AddDate(0, 0, -offset)
	case "month":
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location())
	default: // day
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	}
}

// DayBucketLabels 返回 [startTime, endTime) 内按 Asia/Shanghai 自然日的完整 label 序列（升序）。
// 供其它「按天聚合」的图表数据（如代理商趋势）复用同一套补桶口径。
func DayBucketLabels(startTime, endTime time.Time) []string {
	if !endTime.After(startTime) {
		return nil
	}
	step, formatLabel := trendStepFor("day")
	cur := alignTrendBucketStart(startTime.In(trendGapLocation), "day")
	out := make([]string, 0, 32)
	for cur.Before(endTime) && len(out) < trendGapMaxBuckets {
		out = append(out, formatLabel(cur))
		cur = step(cur)
	}
	if len(out) >= trendGapMaxBuckets {
		return nil
	}
	return out
}
