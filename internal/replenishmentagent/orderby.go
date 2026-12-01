package replenishmentagent

import (
	"fmt"
	"strings"
	"time"
)

// orderByPrefix begins the line naming the day an order must be placed
// by (ADR-0084 As built S2l2).
const orderByPrefix = "Order by "

// orderBy is the line naming the day an order of the proposal must be
// placed by, its run line dating it back by a planned delivery time of
// days (S2l2, the run's rule): the order's day (the requisition's, so a
// day a person moved since moves it too) less the days in calendar days,
// or the run's day when that is earlier, the order then too late for its
// day. Without a planned delivery time it names none ("").
func (rv *review) orderBy(requisition string, p proposal) (string, error) {
	d, dated := rv.deliveries[requisition]
	if !dated {
		return "", nil
	}
	day := rv.day(p)
	need, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return "", fmt.Errorf("replenishmentagent: the day requisition %s is needed by, %q: %w", requisition, day, err)
	}
	by := need.AddDate(0, 0, -d).Format(time.DateOnly)
	if by >= rv.runDate {
		return fmt.Sprintf("%s%s: planned delivery %d days", orderByPrefix, by, d), nil
	}
	return fmt.Sprintf("%s%s: planned delivery %d days, too late for %s", orderByPrefix, rv.runDate, d, day), nil
}

// orderByNamed checks the line naming the day an order must be placed by:
// exactly the one orderBy works out when the proposal's run line has a
// planned delivery time, none when it has not. The refusal tells the
// line wanted.
func (rv *review) orderByNamed(requisition string, p proposal, lines []string) error {
	want, err := rv.orderBy(requisition, p)
	if err != nil {
		return err
	}
	var named []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, orderByPrefix) {
			named = append(named, l)
		}
	}
	switch {
	case want == "" && len(named) == 0, len(named) == 1 && named[0] == want:
		return nil
	case want == "":
		return fmt.Errorf("%w: want no %q line", ErrOrderBy, strings.TrimSpace(orderByPrefix))
	}
	return fmt.Errorf("%w: want %q", ErrOrderBy, want)
}
