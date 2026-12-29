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

func TestCronNextWhenTheClockChanges(t *testing.T) {
	for _, c := range []struct{ text, place, after, want string }{
		{"0 9 * * *", "Europe/Madrid", "2026-12-25T10:00:00Z", "2026-12-26T08:00:00Z"},
		{"0 9 * * *", "Asia/Kolkata", "2026-12-25T10:00:00Z", "2026-12-26T03:30:00Z"},
		// Madrid, 29 March 2026: from 2:00 to 3:00. 2:30 does not exist.
		{"30 2 * * *", "Europe/Madrid", "2026-03-28T12:00:00Z", "2026-03-29T01:30:00Z"},
		{"30 2 * * *", "Europe/Madrid", "2026-03-29T01:30:00Z", "2026-03-30T00:30:00Z"},
		{"0 * * * *", "Europe/Madrid", "2026-03-29T00:30:00Z", "2026-03-29T01:00:00Z"},
		// Madrid, 25 October 2026: 2:30 comes twice, at 0:30 and at 1:30 UTC.
		{"30 2 * * *", "Europe/Madrid", "2026-10-24T12:00:00Z", "2026-10-25T00:30:00Z"},
		{"30 2 * * *", "Europe/Madrid", "2026-10-25T00:30:00Z", "2026-10-26T01:30:00Z"},
		{"30 2 * * *", "Europe/Madrid", "2026-10-25T01:10:00Z", "2026-10-26T01:30:00Z"},
		{"30 * * * *", "Europe/Madrid", "2026-10-25T00:30:00Z", "2026-10-25T01:30:00Z"},
		// New York changes on another day, and Lord Howe by half an hour.
		{"30 1 * * *", "America/New_York", "2026-11-01T05:30:00Z", "2026-11-02T06:30:00Z"},
		{"15 2 * * *", "Australia/Lord_Howe", "2026-10-03T00:00:00Z", "2026-10-03T15:45:00Z"},
	} {
		schedule, err := parseCron(c.text)
		if err != nil {
			t.Fatal(err)
		}
		place, err := time.LoadLocation(c.place)
		if err != nil {
			t.Fatal(err)
		}
		after, _ := time.Parse(time.RFC3339, c.after)
		got, ok := schedule.nextIn(after, place)
		if !ok || got.UTC().Format(time.RFC3339) != c.want {
			t.Errorf("%s in %s after %s: %v, want %s", c.text, c.place, c.after, got.UTC(), c.want)
		}
	}
}
