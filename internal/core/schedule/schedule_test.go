package schedule

import (
	"testing"
	"time"
)

// berlin loads the zone the DST tests use; a machine without zoneinfo skips them, as the existing
// window tests do.
func berlin(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skipf("no zoneinfo for Europe/Berlin: %v", err)
	}
	return loc
}

func mustUTC(t *testing.T, value string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("parse %q: %v", value, err)
	}
	return at
}

// TestDailyKeepsTheWallClockAcrossDST: 18:00 is 18:00 on both sides of both transitions. The zone
// decides the instant, so the hour never moves.
func TestDailyKeepsTheWallClockAcrossDST(t *testing.T) {
	loc := berlin(t)
	spec := Spec{Kind: Daily, Time: "18:00"}
	// The Sunday the clocks jump is 2026-03-29 (spring) and 2026-10-25 (fall).
	for _, raw := range []string{"2026-03-28T12:00:00Z", "2026-03-30T12:00:00Z", "2026-10-24T12:00:00Z", "2026-10-26T12:00:00Z"} {
		at := mustUTC(t, raw)
		got := Latest(spec, loc, at).In(loc)
		if got.Hour() != 18 || got.Minute() != 0 {
			t.Fatalf("Latest(%s) = %s, want 18:00 local", raw, got)
		}
		if got.After(at) {
			t.Fatalf("Latest(%s) = %s is after the target", raw, got)
		}
	}
}

// TestWeeklyAroundTheWeekdayBoundary: the latest Monday 09:00 is the Monday of the same week, even
// when the target is the Monday itself before 09:00 (then the previous week's Monday).
func TestWeeklyAroundTheWeekdayBoundary(t *testing.T) {
	loc := time.UTC
	spec := Spec{Kind: Weekly, Time: "09:00", Weekday: int(time.Monday)}
	wednesday := mustUTC(t, "2026-12-09T15:00:00Z") // a Wednesday
	got := Latest(spec, loc, wednesday)
	want := mustUTC(t, "2026-12-07T09:00:00Z")
	if !got.Equal(want) {
		t.Fatalf("Latest = %s, want %s", got, want)
	}
	mondayEarly := mustUTC(t, "2026-12-07T08:00:00Z")
	got = Latest(spec, loc, mondayEarly)
	want = mustUTC(t, "2026-11-30T09:00:00Z")
	if !got.Equal(want) {
		t.Fatalf("Latest before the wall time = %s, want %s", got, want)
	}
	next := Next(spec, loc, mondayEarly)
	if !next.Equal(mustUTC(t, "2026-12-07T09:00:00Z")) {
		t.Fatalf("Next = %s, want the same Monday at 09:00", next)
	}
}

// TestMonthlyDayThirtyOneInFebruaryRunsOnTheLastDay: day 31 means the month's end, not March.
func TestMonthlyDayThirtyOneInFebruaryRunsOnTheLastDay(t *testing.T) {
	loc := time.UTC
	spec := Spec{Kind: Monthly, Time: "09:00", Day: 31}
	// The target is past the clamped February occurrence, so Latest returns it rather than stepping
	// back into January.
	got := Latest(spec, loc, mustUTC(t, "2026-02-28T12:00:00Z"))
	want := mustUTC(t, "2026-02-28T09:00:00Z")
	if !got.Equal(want) {
		t.Fatalf("Latest = %s, want %s", got, want)
	}
	next := Next(spec, loc, want)
	if !next.Equal(mustUTC(t, "2026-03-31T09:00:00Z")) {
		t.Fatalf("Next after the clamped day = %s, want March 31", next)
	}
}

// TestMonthlyStepSurvivesAShortPreviousMonth: the month step must not normalize forward when the
// adjacent month is shorter than the rule's day, so Latest stays at or before now and Next does not
// skip a month (ADR 0016).
func TestMonthlyStepSurvivesAShortPreviousMonth(t *testing.T) {
	loc := time.UTC
	now := mustUTC(t, "2026-03-15T12:00:00Z")
	for _, day := range []int{29, 30, 31} {
		spec := Spec{Kind: Monthly, Time: "09:00", Day: day}
		got := Latest(spec, loc, now)
		if got.After(now) {
			t.Fatalf("Latest(day %d) = %s is after now %s", day, got, now)
		}
		if want := mustUTC(t, "2026-02-28T09:00:00Z"); !got.Equal(want) {
			t.Fatalf("Latest(day %d) = %s, want %s", day, got, want)
		}
	}
	day31 := Spec{Kind: Monthly, Time: "09:00", Day: 31}
	next := Next(day31, loc, mustUTC(t, "2026-01-31T09:00:00Z"))
	if !next.Equal(mustUTC(t, "2026-02-28T09:00:00Z")) {
		t.Fatalf("Next after January 31 = %s, want February 28", next)
	}
}

// TestOwedNeverReturnsAFutureOccurrence: a rule whose day falls past the current month's length is
// owed only for an occurrence at or before now, so the scheduler cannot fire it repeatedly.
func TestOwedNeverReturnsAFutureOccurrence(t *testing.T) {
	loc := time.UTC
	spec := Spec{Kind: Monthly, Time: "09:00", Day: 31}
	now := mustUTC(t, "2026-03-15T12:00:00Z")
	due, ok := Owed(spec, loc, now, mustUTC(t, "2026-01-01T00:00:00Z"), mustUTC(t, "2026-02-28T09:00:00Z"))
	if ok {
		t.Fatalf("Owed = %s, %v; the February occurrence was already run", due, ok)
	}
	due, ok = Owed(spec, loc, now, mustUTC(t, "2026-01-01T00:00:00Z"), mustUTC(t, "2026-01-31T09:00:00Z"))
	if !ok || !due.Equal(mustUTC(t, "2026-02-28T09:00:00Z")) {
		t.Fatalf("Owed = %s, %v; want the February occurrence", due, ok)
	}
	if due.After(now) {
		t.Fatalf("Owed returned a future occurrence %s after %s", due, now)
	}
}

// TestLatestNextAtExactInstants: an occurrence at the target is "at or before", and Next is strictly
// after.
func TestLatestNextAtExactInstants(t *testing.T) {
	loc := time.UTC
	spec := Spec{Kind: Daily, Time: "18:00"}
	exact := mustUTC(t, "2026-12-11T18:00:00Z")
	if got := Latest(spec, loc, exact); !got.Equal(exact) {
		t.Fatalf("Latest(at exact) = %s, want %s", got, exact)
	}
	if got := Next(spec, loc, exact); !got.Equal(mustUTC(t, "2026-12-12T18:00:00Z")) {
		t.Fatalf("Next(at exact) = %s, want the next day", got)
	}
}

// TestPeriodIsOneCalendarUnit: the first run of each kind covers one day, one week or one calendar
// month back, with the monthly day clamped.
func TestPeriodIsOneCalendarUnit(t *testing.T) {
	loc := time.UTC
	to := mustUTC(t, "2026-03-31T12:00:00Z")
	if got := Period(Spec{Kind: Daily, Time: "09:00"}, to, loc); !got.Equal(mustUTC(t, "2026-03-30T12:00:00Z")) {
		t.Fatalf("daily period = %s, want one day back", got)
	}
	if got := Period(Spec{Kind: Weekly, Time: "09:00", Weekday: 1}, to, loc); !got.Equal(mustUTC(t, "2026-03-24T12:00:00Z")) {
		t.Fatalf("weekly period = %s, want one week back", got)
	}
	if got := Period(Spec{Kind: Monthly, Time: "09:00", Day: 31}, to, loc); !got.Equal(mustUTC(t, "2026-02-28T12:00:00Z")) {
		t.Fatalf("monthly period = %s, want the clamped previous month", got)
	}
}

// TestWindowNeverStartsAfterItEnds: a future baseline cannot invert the window.
func TestWindowNeverStartsAfterItEnds(t *testing.T) {
	loc := time.UTC
	spec := Spec{Kind: Daily, Time: "18:00"}
	now := mustUTC(t, "2026-12-11T20:00:00Z")
	from, to := Window(spec, loc, now, time.Time{}, now.Add(time.Hour))
	if from.After(to) {
		t.Fatalf("window starts at %s after it ends at %s", from, to)
	}
	lastOK := mustUTC(t, "2026-12-10T20:00:00Z")
	from, _ = Window(spec, loc, now, time.Time{}, lastOK)
	if !from.Equal(lastOK) {
		t.Fatalf("window start = %s, want the last success %s", from, lastOK)
	}
}

// TestOwedServesAMissedOccurrenceOnce: seven missed days produce one due instant, and an attempt or
// a creation at that instant settles it.
func TestOwedServesAMissedOccurrenceOnce(t *testing.T) {
	loc := time.UTC
	spec := Spec{Kind: Daily, Time: "18:00"}
	now := mustUTC(t, "2026-12-11T20:00:00Z")
	created := mustUTC(t, "2026-12-01T08:00:00Z")
	due, ok := Owed(spec, loc, now, created, mustUTC(t, "2026-12-02T18:00:00Z"))
	if !ok || !due.Equal(mustUTC(t, "2026-12-11T18:00:00Z")) {
		t.Fatalf("Owed = %s, %v; want the latest occurrence", due, ok)
	}
	if _, ok := Owed(spec, loc, now, created, due); ok {
		t.Fatal("an attempt at the due instant left the occurrence owed")
	}
	if _, ok := Owed(spec, loc, now, now.Add(time.Hour), time.Time{}); ok {
		t.Fatal("a rule created after the occurrence was owed")
	}
}

// TestValidateRejectsImpossibleSpecs: an impossible time, weekday or day never becomes an occurrence.
func TestValidateRejectsImpossibleSpecs(t *testing.T) {
	for _, spec := range []Spec{
		{Kind: "hourly", Time: "09:00"},
		{Kind: Daily, Time: "24:00"},
		{Kind: Daily, Time: "09:70"},
		{Kind: Daily, Time: "nine"},
		{Kind: Weekly, Time: "09:00", Weekday: 7},
		{Kind: Monthly, Time: "09:00", Day: 0},
		{Kind: Monthly, Time: "09:00", Day: 32},
	} {
		if err := spec.Validate(); err == nil {
			t.Fatalf("Validate(%+v) accepted an impossible spec", spec)
		}
	}
	if err := (Spec{Kind: Daily, Time: "09:00"}).Validate(); err != nil {
		t.Fatalf("Validate rejected a daily spec: %v", err)
	}
}
