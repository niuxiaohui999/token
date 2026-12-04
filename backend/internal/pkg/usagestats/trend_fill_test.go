package usagestats

import (
	"testing"
	"time"
)

func mustShanghai(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

func TestFillTrendGaps_DayMonthRange(t *testing.T) {
	loc := mustShanghai(t)
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, loc)
	end := time.Date(2026, 10, 1, 0, 0, 0, 0, loc)
	points := []TrendDataPoint{
		{Date: "2026-09-16", Requests: 100, ActualCost: 1.5},
		{Date: "2026-09-29", Requests: 5, ActualCost: 0.2},
	}

	filled := FillTrendGaps(points, start, end, "day")
	if len(filled) != 30 {
		t.Fatalf("expect 30 buckets, got %d", len(filled))
	}
	if filled[0].Date != "2026-09-01" || filled[29].Date != "2026-09-30" {
		t.Fatalf("boundary labels wrong: %s .. %s", filled[0].Date, filled[29].Date)
	}
	if filled[15].Date != "2026-09-16" || filled[15].Requests != 100 || filled[15].ActualCost != 1.5 {
		t.Fatalf("existing bucket not preserved at idx 15: %+v", filled[15])
	}
	// 空桶必须为零值（存在但没有数据 ≠ 从序列里消失）
	for i, p := range filled {
		if p.Date == "2026-09-16" || p.Date == "2026-09-29" {
			continue
		}
		if p.Requests != 0 || p.TotalTokens != 0 || p.ActualCost != 0 {
			t.Fatalf("bucket %d (%s) should be zero, got %+v", i, p.Date, p)
		}
	}
}

func TestFillTrendGaps_HourAcrossMidnight(t *testing.T) {
	loc := mustShanghai(t)
	start := time.Date(2026, 10, 15, 22, 0, 0, 0, loc)
	end := time.Date(2026, 10, 16, 2, 0, 0, 0, loc)
	points := []TrendDataPoint{{Date: "2026-10-15 23:00", Requests: 3}}

	filled := FillTrendGaps(points, start, end, "hour")
	if len(filled) != 4 {
		t.Fatalf("expect 4 hourly buckets, got %d (%+v)", len(filled), filled)
	}
	expected := []string{"2026-10-15 22:00", "2026-10-15 23:00", "2026-10-16 00:00", "2026-10-16 01:00"}
	for i, want := range expected {
		if filled[i].Date != want {
			t.Fatalf("bucket %d: want %s got %s", i, want, filled[i].Date)
		}
	}
	if filled[1].Requests != 3 {
		t.Fatalf("existing hour bucket lost: %+v", filled[1])
	}
}

func TestFillTrendGaps_WeekLabels(t *testing.T) {
	loc := mustShanghai(t)
	start := time.Date(2026, 10, 5, 0, 0, 0, 0, loc) // 周一
	end := time.Date(2026, 10, 26, 0, 0, 0, 0, loc)  // 3 周后

	filled := FillTrendGaps(nil, start, end, "week")
	if len(filled) != 3 {
		t.Fatalf("expect 3 week buckets, got %d", len(filled))
	}
	for _, p := range filled {
		if len(p.Date) != 7 || p.Date[4] != '-' {
			t.Fatalf("week label format wrong: %q", p.Date)
		}
	}
	// 2026-10-05 起连续三周：2026 年第 41、42、43 周
	if filled[0].Date != "2026-41" {
		t.Fatalf("expect ISO week 2026-41, got %s", filled[0].Date)
	}
}

func TestFillTrendGaps_EdgeCases(t *testing.T) {
	loc := mustShanghai(t)

	// 空输入 + 单日区间 → 1 个零桶
	oneDay := FillTrendGaps(nil, time.Date(2026, 10, 15, 0, 0, 0, 0, loc), time.Date(2026, 10, 16, 0, 0, 0, 0, loc), "day")
	if len(oneDay) != 1 || oneDay[0].Date != "2026-10-15" {
		t.Fatalf("single-day fill wrong: %+v", oneDay)
	}

	// 起止相同 → 原样返回
	empty := FillTrendGaps(nil, time.Date(2026, 10, 15, 0, 0, 0, 0, loc), time.Date(2026, 10, 15, 0, 0, 0, 0, loc), "day")
	if len(empty) != 0 {
		t.Fatalf("zero range should stay empty, got %d", len(empty))
	}

	// 区间外残余行保留且有序
	points := []TrendDataPoint{
		{Date: "2026-09-30", Requests: 9}, // 在区间内
		{Date: "2026-11-02", Requests: 7}, // 区间外（时区/越界残余）
	}
	filled := FillTrendGaps(points, time.Date(2026, 10, 1, 0, 0, 0, 0, loc), time.Date(2026, 10, 3, 0, 0, 0, 0, loc), "day")
	if len(filled) != 4 {
		t.Fatalf("expect 2 fill + 2 leftovers = 4, got %d", len(filled))
	}
	if filled[0].Date != "2026-09-30" || filled[3].Date != "2026-11-02" {
		t.Fatalf("leftover merging/ordering wrong: %+v", filled)
	}
}
