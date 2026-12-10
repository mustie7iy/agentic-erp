package ds

import (
	"strings"
	"testing"
)

// TestRegion: a region carries its id for the swap, says its changes when
// it is live, and names what it replaces when sent out of band.
func TestRegion(t *testing.T) {
	for name, tc := range map[string]struct {
		r    Region
		want string
	}{
		"live":        {Region{ID: "totals", Live: true, Body: Raw("1")}, `<div aria-live="polite" id="totals">1</div>`},
		"row":         {Region{ID: "buttons", Row: true}, `<div class="erp-row" id="buttons"></div>`},
		"stack":       {Region{ID: "line-3", Stack: true, Body: Raw("content")}, `<div class="erp-stack" id="line-3">content</div>`},
		"out of band": {Region{Swap: "innerHTML:#totals", Body: Raw("2")}, `<div hx-swap-oob="innerHTML:#totals">2</div>`},
	} {
		t.Run(name, func(t *testing.T) {
			if got := html(t, locale(t), tc.r); strings.TrimSpace(got) != tc.want {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
	cancelledRefused(t, Region{})
}
