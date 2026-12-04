package service

import (
	"testing"
	"time"
)

// 月限额与 5h/1d/7d 的滚动窗口语义不同：它按自然月（东八区）切窗，
// 跨月即归零，而不是 window_start 加上固定时长。这里锁住三条边界：
// 上月末最后一秒算过期、本月第一天 00:00:00 不算过期、nil 视为过期。
func TestIsMonthlyWindowExpired(t *testing.T) {
	monthStart := MonthlyWindowStart(time.Now())
	lastMomentOfPrevMonth := monthStart.Add(-time.Second)
	prevMonthSameDay := monthStart.AddDate(0, -1, 0)

	tests := []struct {
		name  string
		start *time.Time
		want  bool
	}{
		{"nil window means expired", nil, true},
		{"previous month is expired", &prevMonthSameDay, true},
		{"one second before this month is expired", &lastMomentOfPrevMonth, true},
		{"month start itself is not expired", &monthStart, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsMonthlyWindowExpired(tc.start); got != tc.want {
				t.Fatalf("IsMonthlyWindowExpired(%v) = %v, want %v", tc.start, got, tc.want)
			}
		})
	}
}

func TestMonthlyWindowStartAndNext(t *testing.T) {
	loc := RateLimitMonthlyLocation

	from := time.Date(2026, 11, 13, 10, 0, 0, 0, loc)
	if got, want := MonthlyWindowStart(from), time.Date(2026, 11, 1, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("MonthlyWindowStart = %v, want %v", got, want)
	}
	if got, want := NextMonthlyWindowStart(from), time.Date(2026, 12, 1, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("NextMonthlyWindowStart = %v, want %v", got, want)
	}

	// 跨年：12 月的下一个月必须是次年 1 月。
	dec := time.Date(2026, 12, 31, 23, 59, 59, 0, loc)
	if got, want := NextMonthlyWindowStart(dec), time.Date(2027, 1, 1, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("NextMonthlyWindowStart(年尾) = %v, want %v", got, want)
	}

	// 2 月天数不同，月起点必须是 1 日而不是"加 30 天"。
	feb := time.Date(2027, 2, 28, 12, 0, 0, 0, loc)
	if got, want := NextMonthlyWindowStart(feb), time.Date(2027, 3, 1, 0, 0, 0, 0, loc); !got.Equal(want) {
		t.Fatalf("NextMonthlyWindowStart(2月末) = %v, want %v", got, want)
	}
}

// 账期时区固定 +08:00：UTC 11-30 16:30 在东八区已是 12-01 00:30，
// 月窗口必须按东八区判定，否则月初会多算 8 小时。
func TestMonthlyWindowUsesShanghaiCalendar(t *testing.T) {
	utc := time.Date(2026, 11, 30, 16, 30, 0, 0, time.UTC)
	start := MonthlyWindowStart(utc)
	want := time.Date(2026, 12, 1, 0, 0, 0, 0, RateLimitMonthlyLocation)
	if !start.Equal(want) {
		t.Fatalf("MonthlyWindowStart(UTC 11-30 16:30) = %v, want %v（东八区已跨月）", start, want)
	}
}

// EffectiveUsage30d 跨月必须归零，否则月初第一个请求会被上月用量挡住。
func TestAPIKeyRateLimitData_EffectiveUsage30d(t *testing.T) {
	cur := MonthlyWindowStart(time.Now())
	prev := cur.AddDate(0, -1, 0)

	cases := []struct {
		name string
		data APIKeyRateLimitData
		want float64
	}{
		{"current month keeps usage", APIKeyRateLimitData{Usage30d: 12.5, Window30dStart: &cur}, 12.5},
		{"previous month reports zero", APIKeyRateLimitData{Usage30d: 12.5, Window30dStart: &prev}, 0},
		{"nil window reports zero", APIKeyRateLimitData{Usage30d: 12.5}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.data.EffectiveUsage30d(); got != tc.want {
				t.Fatalf("EffectiveUsage30d = %v, want %v", got, tc.want)
			}
		})
	}
}
