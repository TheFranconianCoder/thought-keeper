// Package schedule is the pure arithmetic of a scheduled Ask: when a rule is due, which occurrence
// is the latest one, when the next one is, and which absolute window a run covers.
//
// A schedule is a WALL CLOCK. A rule stores "18:00" and an IANA zone, and every occurrence is built
// with time.Date in that zone, so a DST transition moves the instant but never the hour (ADR 0016).
// A monthly day past the month's length runs on the month's last day. A nonexistent or ambiguous
// wall time follows Go's normalization: no custom DST arithmetic lives here.
package schedule

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Kind is the cadence of a rule. A rule fires at most once per period; two times a day are two
// rules.
type Kind string

const (
	Daily   Kind = "daily"
	Weekly  Kind = "weekly"
	Monthly Kind = "monthly"
)

// Spec is one rule's schedule: the cadence, the wall clock and the fields the cadence needs.
type Spec struct {
	Kind Kind
	// Time is the wall clock as HH:MM in the rule's zone.
	Time string
	// Weekday is 0=Sunday..6=Saturday and only used by a weekly rule.
	Weekday int
	// Day is 1..31 and only used by a monthly rule. A day past the month's length runs on the last
	// day of that month.
	Day int
}

// Validate reports whether a spec can produce an occurrence.
func (s Spec) Validate() error {
	if _, _, err := parseClock(s.Time); err != nil {
		return err
	}
	switch s.Kind {
	case Daily:
		return nil
	case Weekly:
		if s.Weekday < 0 || s.Weekday > 6 {
			return fmt.Errorf("schedule: weekday must be 0..6, got %d", s.Weekday)
		}
		return nil
	case Monthly:
		if s.Day < 1 || s.Day > 31 {
			return fmt.Errorf("schedule: day must be 1..31, got %d", s.Day)
		}
		return nil
	default:
		return fmt.Errorf("schedule: unknown kind %q", s.Kind)
	}
}

// parseClock reads HH:MM.
func parseClock(value string) (hour, minute int, err error) {
	value = strings.TrimSpace(value)
	left, right, ok := strings.Cut(value, ":")
	if !ok || len(left) == 0 || len(right) != 2 {
		return 0, 0, fmt.Errorf("schedule: time must be HH:MM, got %q", value)
	}
	hour, err = strconv.Atoi(left)
	if err != nil || hour < 0 || hour > 23 {
		return 0, 0, fmt.Errorf("schedule: hour out of range in %q", value)
	}
	minute, err = strconv.Atoi(right)
	if err != nil || minute < 0 || minute > 59 {
		return 0, 0, fmt.Errorf("schedule: minute out of range in %q", value)
	}
	return hour, minute, nil
}

// Latest returns the latest occurrence at or before at. A valid spec always has one.
func Latest(s Spec, loc *time.Location, at time.Time) time.Time {
	candidate := candidateAt(s, loc, at)
	// A DST skip can shift a wall time forward; one step back finds the previous occurrence.
	for i := 0; i < 4 && candidate.After(at); i++ {
		candidate = stepBack(s, loc, candidate)
	}
	return candidate
}

// Next returns the first occurrence strictly after after.
func Next(s Spec, loc *time.Location, after time.Time) time.Time {
	next := stepForward(s, loc, Latest(s, loc, after))
	for i := 0; i < 4 && !next.After(after); i++ {
		next = stepForward(s, loc, next)
	}
	return next
}

// Period returns the start of the period that ends at to: one calendar day, one week or one
// calendar month back in the rule's zone, with a monthly day clamped to the month's length. It is
// the window of a rule's FIRST run — a fresh rule produces a useful digest, and a rule paused for
// months cannot produce a months-long one.
func Period(s Spec, to time.Time, loc *time.Location) time.Time {
	// Every step is taken in the rule's zone so a DST transition between the server's zone and the
	// rule's zone cannot move the first window off a calendar day or week (ADR 0017).
	local := to.In(loc)
	switch s.Kind {
	case Weekly:
		return local.AddDate(0, 0, -7)
	case Monthly:
		y, m, d := local.Date()
		prev := time.Date(y, m-1, 1, 0, 0, 0, 0, loc)
		day := d
		if last := daysIn(prev.Year(), prev.Month()); day > last {
			day = last
		}
		h, mi, sec := local.Clock()
		return time.Date(prev.Year(), prev.Month(), day, h, mi, sec, to.Nanosecond(), loc)
	default:
		return local.AddDate(0, 0, -1)
	}
}

// Window returns the absolute window a run covers: to is now, and from is the end of the last
// successful run, otherwise one period back. The window never starts after it ends.
func Window(s Spec, loc *time.Location, now, created, lastOK time.Time) (from, to time.Time) {
	_ = created // a fresh rule's first run still covers one period (ADR 0017)
	to = now
	from = lastOK
	if from.IsZero() || !from.Before(to) {
		from = Period(s, to, loc)
	}
	if from.After(to) {
		from = to
	}
	return from, to
}

// Owed says whether an occurrence is owed and which one. The latest occurrence at or before now is
// owed when it is later than both the rule's creation and its last attempt: a week of downtime
// produces one run, never seven (ADR 0016).
func Owed(s Spec, loc *time.Location, now, created, lastRun time.Time) (due time.Time, ok bool) {
	due = Latest(s, loc, now)
	base := created
	if lastRun.After(base) {
		base = lastRun
	}
	return due, due.After(base)
}

// candidateAt builds the occurrence in at's day, week or month.
func candidateAt(s Spec, loc *time.Location, at time.Time) time.Time {
	hour, minute, _ := parseClock(s.Time) //nolint:errcheck // Spec is validated before any call, so the clock parses
	local := at.In(loc)
	switch s.Kind {
	case Weekly:
		back := (int(local.Weekday()) - s.Weekday + 7) % 7
		y, m, d := local.AddDate(0, 0, -back).Date()
		return time.Date(y, m, d, hour, minute, 0, 0, loc)
	case Monthly:
		y, m, _ := local.Date()
		day := s.Day
		if last := daysIn(y, m); day > last {
			day = last
		}
		return time.Date(y, m, day, hour, minute, 0, 0, loc)
	default:
		y, m, d := local.Date()
		return time.Date(y, m, d, hour, minute, 0, 0, loc)
	}
}

// stepBack moves one period back from an occurrence that is after the target.
func stepBack(s Spec, loc *time.Location, from time.Time) time.Time {
	switch s.Kind {
	case Weekly:
		return from.AddDate(0, 0, -7)
	case Monthly:
		// Anchor on the first of the previous month so a short adjacent month cannot normalize the
		// occurrence day forward into the same month; candidateAt applies the day clamp.
		y, m, _ := from.In(loc).Date()
		return candidateAt(s, loc, time.Date(y, m-1, 1, 12, 0, 0, 0, loc))
	default:
		return from.AddDate(0, 0, -1)
	}
}

// stepForward moves one period forward from an occurrence.
func stepForward(s Spec, loc *time.Location, from time.Time) time.Time {
	switch s.Kind {
	case Weekly:
		return from.AddDate(0, 0, 7)
	case Monthly:
		// Anchor on the first of the next month so a short adjacent month cannot normalize the
		// occurrence day forward into the same month; candidateAt applies the day clamp.
		y, m, _ := from.In(loc).Date()
		return candidateAt(s, loc, time.Date(y, m+1, 1, 12, 0, 0, 0, loc))
	default:
		return from.AddDate(0, 0, 1)
	}
}

// daysIn is the length of the month y/m.
func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
