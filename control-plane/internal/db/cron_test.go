package db

import (
	"testing"
	"time"
)

func TestCronNext(t *testing.T) {
	// A Friday.
	now := time.Date(2026, 12, 25, 10, 30, 15, 0, time.UTC)
	for text, want := range map[string]string{
		"* * * * *":         "2026-12-25T10:31",
		"30 10 * * *":       "2026-12-26T10:30", // now is not after now
		"0 * * * *":         "2026-12-25T11:00",
		"0 3 * * *":         "2026-12-26T03:00",
		"15 4 * * 0":        "2026-12-27T04:15",
		"15 4 * * 7":        "2026-12-27T04:15",
		"*/20 9-17 * * 1-5": "2026-12-25T10:40",
		"0 0 1 * *":         "2027-01-01T00:00",
		"0 0 13 * 1":        "2026-12-28T00:00", // the 13th or a Monday
		"0 0 29 2 *":        "2028-02-29T00:00",
		"5,50 10 * * *":     "2026-12-25T10:50",
	} {
		schedule, err := parseCron(text)
		if err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		got, ok := schedule.next(now)
		if !ok || got.Format("2006-01-02T15:04") != want {
			t.Errorf("%s: %v, want %s", text, got, want)
		}
	}
	for _, text := range []string{"", "daily", "@daily", "* * * *", "60 * * * *", "* 24 * * *", "* * 0 * *", "*/0 * * * *", "5-1 * * * *", "a * * * *", "-1 * * * *", "* * * * 8"} {
		if _, err := parseCron(text); err == nil {
			t.Errorf("%q: no error", text)
		}
	}
	never, err := parseCron("0 0 31 2 *")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := never.next(now); ok {
		t.Errorf("31 February: %v", got)
	}
}
