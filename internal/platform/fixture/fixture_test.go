package fixture

import (
	"slices"
	"testing"
	"time"
)

// TestYearsAt: the fixture sets up the year a company's day is in, in any
// time zone, not the machine's local year: on the evening of 31 December
// 2026 in New York (UTC's 1 January 2027) and from 10:00 UTC that day
// (Kiritimati's 1 January) it holds 2027 as well as 2026.
func TestYearsAt(t *testing.T) {
	newYork, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		at   time.Time
		want []int
	}{
		"17 December 2026":                   {time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC), []int{2026}},
		"09:59 UTC on 31 December 2026":      {time.Date(2026, 12, 31, 9, 59, 0, 0, time.UTC), []int{2026}},
		"10:00 UTC on 31 December 2026":      {time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC), []int{2026, 2027}},
		"19:30 New York on 31 December 2026": {time.Date(2026, 12, 31, 19, 30, 0, 0, newYork), []int{2026, 2027}},
		"2 January 2027":                     {time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC), []int{2026, 2027}},
		"1 March 2027":                       {time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC), []int{2026, 2027}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := yearsAt(c.at); !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}
