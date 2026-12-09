//go:build kingbase_test
// +build kingbase_test

// data_type_time_test.go 验证日期时间比较工具对精度、时区及类型差异的处理。
package testutil

import (
	"testing"
	"time"
)

// TestDataTypeTimeEqual 验证各日期时间类型的字段值、时区及精度比较规则。
func TestDataTypeTimeEqual(t *testing.T) {
	utc := time.Date(2024, 2, 29, 10, 20, 30, 123456000, time.UTC)
	shanghai := time.FixedZone("Asia/Shanghai", 8*3600)
	sameCalendar := time.Date(2024, 2, 29, 10, 20, 30, 123456000, shanghai)
	sameInstant := utc.In(shanghai)
	for _, item := range []struct {
		name, declaration string
		mysql             bool
		actual            time.Time
		want              bool
	}{
		{"mysql_datetime_calendar", "DATETIME NULL", true, sameCalendar, true},
		{"mysql_date_calendar", "date", true, sameCalendar, true},
		{"mysql_datetime_changed_hour", "datetime", true, sameInstant, false},
		{"mysql_datetime_changed_day", "datetime", true, sameCalendar.AddDate(0, 0, 1), false},
		{"mysql_datetime_changed_fraction", "datetime(6)", true, sameCalendar.Add(time.Microsecond), false},
		{"mysql_timestamp_instant", "timestamp", true, sameInstant, true},
		{"mysql_timestamp_shifted_instant", "timestamp", true, sameCalendar, false},
		{"oracle_timestamp_calendar", "timestamp", false, sameCalendar, true},
		{"oracle_timestamp_changed_hour", "timestamp", false, sameInstant, false},
		{"oracle_timestamp_tz_instant", "timestamp(6) with time zone", false, sameInstant, true},
		{"oracle_timestamp_tz_shifted_instant", "timestamp(6) with time zone", false, sameCalendar, false},
		{"oracle_timestamp_tz_changed_fraction", "timestamp(6) with time zone", false, sameInstant.Add(time.Microsecond), false},
		{"time_clock_only", "time", true, time.Date(2000, 1, 1, 10, 20, 30, 123456000, shanghai), true},
		{"time_changed_second", "time", true, sameCalendar.Add(time.Second), false},
	} {
		t.Run(item.name, func(t *testing.T) {
			if got := DataTypeTimeEqual(item.actual, utc, item.declaration, item.mysql); got != item.want {
				t.Fatalf("actual=%s expected=%s type=%s mysql=%t: got=%t want=%t", item.actual, utc, item.declaration, item.mysql, got, item.want)
			}
		})
	}
}
