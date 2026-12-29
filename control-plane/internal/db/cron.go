package db

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// cronSchedule is a schedule in the format of crontab: minute, hour, day of the month, month and day
// of the week. Each field has one bit for each value.
type cronSchedule struct {
	minute, hour, day, month, weekday uint64
	anyHour, anyDay, anyWeekday       bool
}

func parseCron(text string) (cronSchedule, error) {
	fields := strings.Fields(text)
	if len(fields) != 5 {
		return cronSchedule{}, fmt.Errorf("a schedule has 5 fields, for example \"0 3 * * *\" for every day at 3:00 UTC")
	}
	var bits [5]uint64
	for i, field := range []struct {
		name     string
		min, max int
	}{{"minute", 0, 59}, {"hour", 0, 23}, {"day of the month", 1, 31}, {"month", 1, 12}, {"day of the week", 0, 7}} {
		value, err := parseCronField(fields[i], field.min, field.max)
		if err != nil {
			return cronSchedule{}, fmt.Errorf("%s %q is not valid: use numbers from %d to %d, *, lists, ranges and steps", field.name, fields[i], field.min, field.max)
		}
		bits[i] = value
	}
	// Sunday is 0 and 7.
	if bits[4]&(1<<7) != 0 {
		bits[4] |= 1
	}
	return cronSchedule{
		minute: bits[0], hour: bits[1], day: bits[2], month: bits[3], weekday: bits[4],
		anyHour: strings.HasPrefix(fields[1], "*"), anyDay: strings.HasPrefix(fields[2], "*"), anyWeekday: strings.HasPrefix(fields[4], "*"),
	}, nil
}

func parseCronField(text string, low, high int) (bits uint64, err error) {
	for _, part := range strings.Split(text, ",") {
		span, stepText, hasStep := strings.Cut(part, "/")
		from, to, step := low, high, 1
		if hasStep {
			if step, err = strconv.Atoi(stepText); err != nil || step < 1 {
				return 0, fmt.Errorf("step")
			}
		}
		if span != "*" {
			first, last, isRange := strings.Cut(span, "-")
			if from, err = strconv.Atoi(first); err != nil {
				return 0, err
			}
			switch {
			case isRange:
				if to, err = strconv.Atoi(last); err != nil {
					return 0, err
				}
			case !hasStep:
				to = from
			}
		}
		if from < low || to > high || from > to {
			return 0, fmt.Errorf("range")
		}
		for value := from; value <= to; value += step {
			bits |= 1 << value
		}
	}
	return bits, nil
}

// onDay follows crontab: with a day of the month and a day of the week, one of them is enough.
func (s cronSchedule) onDay(t time.Time) bool {
	day, weekday := s.day&(1<<t.Day()) != 0, s.weekday&(1<<int(t.Weekday())) != 0
	if s.anyDay || s.anyWeekday {
		return day && weekday
	}
	return day || weekday
}

// next returns the first time after t in the time zone of t, and false when there is none, such as on 31 February.
func (s cronSchedule) next(t time.Time) (time.Time, bool) {
	t = t.Truncate(time.Minute).Add(time.Minute)
	// 29 February can be 8 years away.
	for limit := t.AddDate(9, 0, 0); t.Before(limit); {
		if s.month&(1<<int(t.Month())) == 0 || !s.onDay(t) {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if s.hour&(1<<t.Hour()) == 0 {
			t = t.Add(time.Duration(60-t.Minute()) * time.Minute)
			continue
		}
		if s.minute&(1<<t.Minute()) == 0 {
			t = t.Add(time.Minute)
			continue
		}
		return t, true
	}
	return time.Time{}, false
}

// nextIn is next in a place where the clock changes. "Every hour" follows real time. A fixed hour runs once
// in its day: when the clock jumps over 2:30 it runs at 3:30, and when 2:30 comes twice, the first time.
func (s cronSchedule) nextIn(t time.Time, place *time.Location) (time.Time, bool) {
	if s.anyHour {
		return s.next(t.In(place))
	}
	local := t.In(place)
	wall := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), 0, 0, time.UTC)
	for {
		var ok bool
		if wall, ok = s.next(wall); !ok {
			return wall, false
		}
		if at := atWall(wall, place); at.After(t) {
			return at, true
		}
	}
}

// atWall returns the first moment when the clocks of a place show this time.
func atWall(wall time.Time, place *time.Location) time.Time {
	offset := func(t time.Time) time.Duration {
		_, seconds := t.In(place).Zone()
		return time.Duration(seconds) * time.Second
	}
	before := wall.Add(-offset(wall.Add(-24 * time.Hour)))
	after := wall.Add(-offset(wall.Add(24 * time.Hour)))
	for _, at := range []time.Time{before, after} {
		if at.Add(offset(at)).Equal(wall) {
			return at.In(place)
		}
	}
	return before.In(place)
}
