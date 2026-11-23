package period_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/car12o/gpaudit/period"
)

func month(year int, m time.Month) period.Month {
	return period.Month{Year: year, Month: m}
}

func TestParse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in         string
		want       period.Range
		wantString string
	}{
		{in: "2023", want: period.Range{From: month(2023, time.January), To: month(2023, time.December)}, wantString: "2023"},
		{in: "2023-10", want: period.Range{From: month(2023, time.October), To: month(2023, time.October)}, wantString: "2023-10"},
		{in: "2023-10..2023-12", want: period.Range{From: month(2023, time.October), To: month(2023, time.December)}, wantString: "2023-10..2023-12"},
		{in: "2023-12..2024-01", want: period.Range{From: month(2023, time.December), To: month(2024, time.January)}, wantString: "2023-12..2024-01"},
		{in: "2023-01..2023-12", want: period.Range{From: month(2023, time.January), To: month(2023, time.December)}, wantString: "2023"},
		{in: "2023-10..2023-10", want: period.Range{From: month(2023, time.October), To: month(2023, time.October)}, wantString: "2023-10"},
		{in: "2022-01..2023-12", want: period.Range{From: month(2022, time.January), To: month(2023, time.December)}, wantString: "2022-01..2023-12"},
		{in: "0999-01", want: period.Range{From: month(999, time.January), To: month(999, time.January)}, wantString: "0999-01"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			got, err := period.Parse(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.wantString, got.String())
		})
	}
}

func TestParse_invalid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in      string
		wantErr string
	}{
		{in: "", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "23", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "2023-1", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "2023-10..", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "2023..2024", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "2023-10-01", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: " 2023", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "+202", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "２０２３", wantErr: "use YYYY, YYYY-MM or YYYY-MM..YYYY-MM"},
		{in: "2023-13", wantErr: "month 13 is not between 01 and 12"},
		{in: "2023-00", wantErr: "month 00 is not between 01 and 12"},
		{in: "2023-10..2023-13", wantErr: "month 13 is not between 01 and 12"},
		{in: "2023-12..2023-10", wantErr: "it ends before it starts"},
		{in: "2024-01..2023-12", wantErr: "it ends before it starts"},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			t.Parallel()
			_, err := period.Parse(tt.in)
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestParseMonth(t *testing.T) {
	t.Parallel()
	got, err := period.ParseMonth("2023-10")
	require.NoError(t, err)
	assert.Equal(t, month(2023, time.October), got)
	assert.Equal(t, "2023-10", got.String())

	for _, in := range []string{"2023", "2023-10..2023-11", "2023-13"} {
		t.Run(in, func(t *testing.T) {
			t.Parallel()
			_, err := period.ParseMonth(in)
			require.Error(t, err)
		})
	}
}

func TestMonthOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		at   time.Time
		want period.Month
	}{
		{name: "first second", at: time.Date(2023, 10, 1, 0, 0, 0, 0, time.UTC), want: month(2023, time.October)},
		{name: "last second", at: time.Date(2023, 10, 31, 23, 59, 59, 999999999, time.UTC), want: month(2023, time.October)},
		{name: "last second of a year", at: time.Date(2023, 12, 31, 23, 59, 59, 0, time.UTC), want: month(2023, time.December)},
		{name: "first second of a year", at: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC), want: month(2024, time.January)},
		{name: "wall clock, not UTC", at: time.Date(2023, 11, 1, 0, 30, 0, 0, time.FixedZone("+01", 3600)), want: month(2023, time.November)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, period.MonthOf(tt.at))
		})
	}
}

func TestMonth_Compare(t *testing.T) {
	t.Parallel()
	assert.Equal(t, -1, month(2023, time.December).Compare(month(2024, time.January)))
	assert.Equal(t, 1, month(2023, time.November).Compare(month(2023, time.October)))
	assert.Zero(t, month(2023, time.October).Compare(month(2023, time.October)))
}

func TestRange_Contains(t *testing.T) {
	t.Parallel()
	r := period.Range{From: month(2023, time.November), To: month(2024, time.February)}
	tests := []struct {
		m    period.Month
		want bool
	}{
		{m: month(2023, time.October)},
		{m: month(2023, time.November), want: true},
		{m: month(2023, time.December), want: true},
		{m: month(2024, time.January), want: true},
		{m: month(2024, time.February), want: true},
		{m: month(2024, time.March)},
		{m: month(2022, time.December)},
	}
	for _, tt := range tests {
		t.Run(tt.m.String(), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, r.Contains(tt.m))
		})
	}
}

func FuzzParse(f *testing.F) {
	for _, seed := range []string{"2023", "2023-10", "2023-10..2023-12", "2023-01..2023-12", "2023-13", "x"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r, err := period.Parse(s)
		if err != nil {
			return
		}
		again, err := period.Parse(r.String())
		require.NoError(t, err, "String of %q gives %q", s, r.String())
		assert.Equal(t, r, again)
		assert.LessOrEqual(t, r.From.Compare(r.To), 0)
	})
}
