package pm

import (
	"time"

	"github.com/ragbuaj/NoNameProject/backend/internal/authz"
)

const maxProjectedOccurrences = 100

// Data names the scope columns on maintenance_schedules for authz.Filter.
func Data(alias string) authz.DataType {
	return authz.DataType{
		Sites:      []string{alias + ".site_id"},
		Department: alias + ".department_id",
	}
}

func dateOnly(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// AdvanceDate advances base by value units in UTC date math.
// For UnitMonth, the day-of-month is clamped to the target month's last day
// so that e.g. Jan 31 + 1 month = Feb 28 (or Feb 29 in a leap year).
func AdvanceDate(base time.Time, unit IntervalUnit, value int32) time.Time {
	b := dateOnly(base)
	if value <= 0 {
		return b
	}
	switch unit {
	case UnitDay:
		return b.AddDate(0, 0, int(value))
	case UnitMonth:
		y, m, d := b.Date()
		totalMonths := (y*12 + int(m) - 1) + int(value)
		targetYear := totalMonths / 12
		targetMonth := time.Month(totalMonths%12 + 1)
		lastDay := time.Date(targetYear, targetMonth+1, 0, 0, 0, 0, 0, time.UTC).Day()
		if d > lastDay {
			d = lastDay
		}
		return time.Date(targetYear, targetMonth, d, 0, 0, 0, 0, time.UTC)
	default:
		return b
	}
}

// ProjectFixedOccurrences returns all fixed-schedule due dates falling within
// [from, to] (inclusive), capped at 100 occurrences per schedule.
// When nextDue lies on the anchor cadence, month-end clamping is computed from
// anchor so Jan 31 -> Feb 28 -> Mar 31 is preserved.
func ProjectFixedOccurrences(anchor, nextDue time.Time, unit IntervalUnit, value int32, from, to time.Time) []time.Time {
	if value <= 0 || !unit.Valid() {
		return nil
	}
	a := dateOnly(anchor)
	cur := dateOnly(nextDue)
	from = dateOnly(from)
	to = dateOnly(to)
	if to.Before(from) || cur.After(to) {
		return nil
	}

	// Determine whether nextDue aligns with anchor so we can preserve anchor's
	// original day-of-month for MONTH intervals.
	base := cur
	stepIdx := int32(0)
	if !cur.Before(a) {
		switch unit {
		case UnitDay:
			days := int(cur.Sub(a) / (24 * time.Hour))
			if days%int(value) == 0 {
				base = a
				stepIdx = int32(days / int(value)) //nolint:gosec // bounded by calendar date span
			}
		case UnitMonth:
			ay, am, _ := a.Date()
			cy, cm, _ := cur.Date()
			months := (cy-ay)*12 + int(cm-am)
			if months >= 0 && months%int(value) == 0 {
				k := int32(months / int(value)) //nolint:gosec // bounded by calendar date span
				if AdvanceDate(a, UnitMonth, k*value).Equal(cur) {
					base = a
					stepIdx = k
				}
			}
		}
	}

	// Fast-forward to at or just before from when cur < from.
	if cur.Before(from) {
		switch unit {
		case UnitDay:
			diffDays := int(from.Sub(cur) / (24 * time.Hour))
			skip := int32(diffDays / int(value)) //nolint:gosec // bounded by calendar date span
			if diffDays%int(value) != 0 {
				skip++
			}
			stepIdx += skip
			cur = AdvanceDate(base, UnitDay, stepIdx*value)
		case UnitMonth:
			cy, cm, _ := cur.Date()
			fy, fm, _ := from.Date()
			diffMonths := (fy-cy)*12 + int(fm-cm)
			if diffMonths > int(value) {
				skip := int32(diffMonths/int(value)) - 1 //nolint:gosec // bounded by calendar date span
				if skip > 0 {
					stepIdx += skip
					cur = AdvanceDate(base, UnitMonth, stepIdx*value)
				}
			}
			for cur.Before(from) {
				stepIdx++
				cur = AdvanceDate(base, UnitMonth, stepIdx*value)
			}
		}
	}

	var out []time.Time
	for !cur.After(to) && len(out) < maxProjectedOccurrences {
		if !cur.Before(from) {
			out = append(out, cur)
		}
		stepIdx++
		cur = AdvanceDate(base, unit, stepIdx*value)
	}
	return out
}
