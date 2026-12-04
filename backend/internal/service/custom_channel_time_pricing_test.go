//go:build unit

package service

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func timeConfig(periods ...ChannelTimePricingPeriod) *ChannelTimePricing {
	return &ChannelTimePricing{Timezone: "Asia/Shanghai", Periods: periods}
}

func onePeriod() []ChannelTimePricingPeriod {
	return []ChannelTimePricingPeriod{{StartTime: "09:00", EndTime: "12:00", Multiplier: 2}}
}

func TestValidateChannelTimePricing(t *testing.T) {
	tests := []struct {
		name    string
		config  *ChannelTimePricing
		wantErr string
	}{
		{name: "nil disabled", config: nil},
		{name: "empty disabled", config: &ChannelTimePricing{Timezone: "Asia/Shanghai"}},
		{name: "adjacent", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "12:00", EndTime: "14:00", Multiplier: 1.5})},
		{name: "midnight split", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "00:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "00:00", EndTime: "02:00", Multiplier: 2})},
		{name: "second precision", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00:00", EndTime: "12:00:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "14:00:00", EndTime: "18:00:00", Multiplier: 2})},
		{name: "second precision overlap", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00:00", EndTime: "12:00:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "11:59:59", EndTime: "14:00:00", Multiplier: 2}), wantErr: "overlap"},
		{name: "empty timezone", config: &ChannelTimePricing{Periods: onePeriod()}, wantErr: "timezone"},
		{name: "whitespace timezone", config: &ChannelTimePricing{Timezone: "  ", Periods: onePeriod()}, wantErr: "timezone"},
		{name: "timezone", config: &ChannelTimePricing{Timezone: "UTC+8", Periods: onePeriod()}, wantErr: "timezone"},
		{name: "format", config: timeConfig(ChannelTimePricingPeriod{StartTime: "9:00", EndTime: "12:00", Multiplier: 2}), wantErr: "HH:mm"},
		{name: "equal time", config: timeConfig(ChannelTimePricingPeriod{StartTime: "00:00", EndTime: "00:00", Multiplier: 2}), wantErr: "differ"},
		{name: "equal time non midnight", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "09:00", Multiplier: 2}), wantErr: "differ"},
		// 跨夜合法：22:00–08:00 = 当日 22:00 到次日 08:00，内部拆成 [22:00,24:00) + [00:00,08:00)。
		{name: "cross midnight", config: timeConfig(ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "08:00", Multiplier: 2})},
		{name: "cross midnight second precision", config: timeConfig(ChannelTimePricingPeriod{StartTime: "23:30:00", EndTime: "07:15:00", Multiplier: 0.5})},
		{name: "cross midnight overlaps head", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "08:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "07:00", EndTime: "10:00", Multiplier: 3}), wantErr: "overlap"},
		{name: "cross midnight overlaps tail", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "08:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "20:00", EndTime: "23:00", Multiplier: 3}), wantErr: "overlap"},
		{name: "cross midnight adjacent ok", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "08:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "08:00", EndTime: "22:00", Multiplier: 1.5})},
		{name: "overlap", config: timeConfig(
			ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2},
			ChannelTimePricingPeriod{StartTime: "11:59", EndTime: "14:00", Multiplier: 2}), wantErr: "overlap"},
		{name: "zero", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 0}), wantErr: "greater than 0"},
		{name: "minimum positive", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 0.01})},
		{name: "tiny positive", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 1e-12}), wantErr: "at least 0.01"},
		{name: "below minimum", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 0.001}), wantErr: "at least 0.01"},
		{name: "three decimals", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 1.001}), wantErr: "decimal"},
		{name: "scaled overflow", config: timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: math.MaxFloat64}), wantErr: "finite"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateChannelTimePricing(tt.config)
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.True(t, strings.Contains(err.Error(), tt.wantErr), "error %q does not contain %q", err, tt.wantErr)
		})
	}
}

func TestChannelTimePricingMultiplierAt(t *testing.T) {
	config := timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2})
	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "Shanghai 08:59", at: time.Date(2026, 6, 29, 0, 59, 0, 0, time.UTC), want: 1},
		{name: "Shanghai 09:00", at: time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC), want: 2},
		{name: "Shanghai 11:59", at: time.Date(2026, 6, 29, 3, 59, 0, 0, time.UTC), want: 2},
		{name: "Shanghai 12:00", at: time.Date(2026, 6, 29, 4, 0, 0, 0, time.UTC), want: 1},
		{name: "Shanghai 14:00", at: time.Date(2026, 6, 29, 6, 0, 0, 0, time.UTC), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}

	newYork := &ChannelTimePricing{Timezone: "America/New_York", Periods: onePeriod()}
	at := time.Date(2026, 6, 29, 14, 0, 0, 0, time.UTC)
	require.Equal(t, 1.0, config.MultiplierAt(at))
	require.Equal(t, 2.0, newYork.MultiplierAt(at))
}

func TestChannelTimePricingMultiplierAtWeekdaysOnly(t *testing.T) {
	config := &ChannelTimePricing{
		Timezone:     "Asia/Shanghai",
		WeekdaysOnly: true,
		Periods:      onePeriod(),
	}

	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "Monday in configured timezone", at: time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC), want: 2},
		{name: "Saturday in configured timezone", at: time.Date(2026, 7, 4, 1, 0, 0, 0, time.UTC), want: 1},
		{name: "Sunday in configured timezone", at: time.Date(2026, 7, 5, 1, 0, 0, 0, time.UTC), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}
}

func TestChannelTimePricingMultiplierAtSecondPrecision(t *testing.T) {
	config := timeConfig(ChannelTimePricingPeriod{StartTime: "09:00:30", EndTime: "09:00:45", Multiplier: 2})
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)

	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "before", at: time.Date(2026, 6, 29, 9, 0, 29, 0, shanghai), want: 1},
		{name: "start", at: time.Date(2026, 6, 29, 9, 0, 30, 0, shanghai), want: 2},
		{name: "last matching second", at: time.Date(2026, 6, 29, 9, 0, 44, 999_999_999, shanghai), want: 2},
		{name: "end", at: time.Date(2026, 6, 29, 9, 0, 45, 0, shanghai), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}
}

func TestChannelTimePricingMultiplierAtMidnightSplit(t *testing.T) {
	config := timeConfig(
		ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "00:00", Multiplier: 2},
		ChannelTimePricingPeriod{StartTime: "00:00", EndTime: "02:00", Multiplier: 3},
	)
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "23:59", at: time.Date(2026, 6, 29, 23, 59, 0, 0, shanghai), want: 2},
		{name: "next day 00:00", at: time.Date(2026, 6, 30, 0, 0, 0, 0, shanghai), want: 3},
		{name: "02:00", at: time.Date(2026, 6, 30, 2, 0, 0, 0, shanghai), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}
}

// TestChannelTimePricingMultiplierAtCrossMidnight 覆盖「开始时间晚于结束时间 = 跨夜」的语义：
// 22:00–08:00 表示当日 22:00 到**次日** 08:00（左闭右开）。
func TestChannelTimePricingMultiplierAtCrossMidnight(t *testing.T) {
	config := timeConfig(ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "08:00", Multiplier: 0.5})
	shanghai, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	tests := []struct {
		name string
		at   time.Time
		want float64
	}{
		{name: "21:59:59 before window", at: time.Date(2026, 6, 29, 21, 59, 59, 0, shanghai), want: 1},
		{name: "22:00 window start", at: time.Date(2026, 6, 29, 22, 0, 0, 0, shanghai), want: 0.5},
		{name: "23:30 same day", at: time.Date(2026, 6, 29, 23, 30, 0, 0, shanghai), want: 0.5},
		{name: "00:00 next day", at: time.Date(2026, 6, 30, 0, 0, 0, 0, shanghai), want: 0.5},
		{name: "03:00 next day", at: time.Date(2026, 6, 30, 3, 0, 0, 0, shanghai), want: 0.5},
		{name: "07:59:59 next day", at: time.Date(2026, 6, 30, 7, 59, 59, 0, shanghai), want: 0.5},
		{name: "08:00 window end exclusive", at: time.Date(2026, 6, 30, 8, 0, 0, 0, shanghai), want: 1},
		{name: "12:00 outside", at: time.Date(2026, 6, 30, 12, 0, 0, 0, shanghai), want: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, config.MultiplierAt(tt.at))
		})
	}

	// 跨夜段与白天段以 08:00 相邻：不重叠，各自生效，且跨夜覆盖到次日凌晨。
	adjacent := timeConfig(
		ChannelTimePricingPeriod{StartTime: "22:00", EndTime: "08:00", Multiplier: 0.5},
		ChannelTimePricingPeriod{StartTime: "08:00", EndTime: "22:00", Multiplier: 1.5},
	)
	require.Equal(t, 1.5, adjacent.MultiplierAt(time.Date(2026, 6, 29, 12, 0, 0, 0, shanghai)))
	require.Equal(t, 0.5, adjacent.MultiplierAt(time.Date(2026, 6, 29, 23, 0, 0, 0, shanghai)))
	require.Equal(t, 0.5, adjacent.MultiplierAt(time.Date(2026, 6, 30, 6, 0, 0, 0, shanghai)))
	require.Equal(t, 1.5, adjacent.MultiplierAt(time.Date(2026, 6, 30, 9, 0, 0, 0, shanghai)))
}

func TestChannelTimePricingMultiplierAtDegradesForInvalidConfigurations(t *testing.T) {
	var nilConfig *ChannelTimePricing
	zeroTime := time.Time{}
	validAt := time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC)

	require.Equal(t, 1.0, nilConfig.MultiplierAt(validAt))
	require.Equal(t, 1.0, timeConfig().MultiplierAt(validAt))
	require.Equal(t, 1.0, timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "12:00", Multiplier: 2}).MultiplierAt(zeroTime))
	require.Equal(t, 1.0, (&ChannelTimePricing{Periods: onePeriod()}).MultiplierAt(validAt))
	require.Equal(t, 1.0, (&ChannelTimePricing{Timezone: "  ", Periods: onePeriod()}).MultiplierAt(validAt))
	require.Equal(t, 1.0, (&ChannelTimePricing{Timezone: "UTC+8", Periods: onePeriod()}).MultiplierAt(validAt))
	require.Equal(t, 1.0, timeConfig(ChannelTimePricingPeriod{StartTime: "09:00", EndTime: "09:00", Multiplier: 2}).MultiplierAt(validAt))
}

func TestChannelTimePricingRejectsLocalTimezone(t *testing.T) {
	config := &ChannelTimePricing{Timezone: "Local", Periods: onePeriod()}

	err := validateChannelTimePricing(config)
	require.Error(t, err)
	require.Contains(t, err.Error(), "timezone")
	require.Equal(t, 1.0, config.MultiplierAt(time.Date(2026, 6, 29, 1, 0, 0, 0, time.UTC)))
}
