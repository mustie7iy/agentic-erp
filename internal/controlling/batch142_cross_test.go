package controlling_test

import (
	"strconv"
	"strings"
	"testing"
)

// levelsAsFigures is the margin level report's lines (plan.levels) as a
// row's figures (levelFigures): each group's and level's code and amount,
// then not grouped and the result with its currency.
func levelsAsFigures(t *testing.T, lines []string) string {
	t.Helper()
	var parts []string
	var notGrouped, result string
	for _, l := range lines[1:] {
		value := l[strings.LastIndex(l, ": ")+2:]
		switch {
		case strings.HasPrefix(l, "not grouped: "):
			notGrouped = strings.Fields(value)[0]
		case strings.HasPrefix(l, "result: "):
			result = value
		case strings.HasPrefix(l, "= "):
			parts = append(parts, strings.Fields(l)[1]+" "+strings.Fields(value)[0])
		default:
			parts = append(parts, strings.Fields(l)[0]+" "+strings.Fields(value)[0])
		}
	}
	return strings.Join(parts, " ") + " | not grouped " + notGrouped + " | result " + result
}

// cents is a figures line's amounts by code in minor units, the last two
// keyed "not grouped" and "result".
func cents(t *testing.T, figures string) map[string]int64 {
	t.Helper()
	out := map[string]int64{}
	figures = figures[strings.Index(figures, ": ")+2:]
	figures = strings.NewReplacer("not grouped", "not_grouped", "| ", "").Replace(figures)
	words := strings.Fields(figures)
	for i := 0; i+1 < len(words); i += 2 {
		n, err := strconv.ParseInt(strings.Replace(words[i+1], ".", "", 1), 10, 64)
		if err != nil {
			t.Fatalf("figures %q: %v", figures, err)
		}
		out[words[i]] += n
	}
	return out
}

// TestMarginLayoutsAgreeWithLevels (batch 142's cross check, V164 x V163):
// on the same data, the margin by segment's selection and the margin by
// hierarchy node's company figures are the margin level report's line by
// line (every group, every level, not grouped and the result), and the
// segment rows, and the root node with what lies outside it, add up to
// them code by code. V165's comparison is a column of the V163 report
// itself (compare_with), so its actual figures are that report's.
func TestMarginLayoutsAgreeWithLevels(t *testing.T) {
	t.Run("by segment", func(t *testing.T) {
		m := setupSegmentedMargin(t)
		m.nameCostOfSales(t, levelSection)
		company := levelsAsFigures(t, m.levels(t, ""))
		rows := m.segmentLevels(t, m.DE, "")
		if got := strings.TrimPrefix(rows[1], "selection: "); got != company {
			t.Errorf("the selection: got %s, want the margin level report's %s", got, company)
		}
		sum := map[string]int64{}
		for _, r := range rows[2:] {
			for code, n := range cents(t, strings.TrimSuffix(r, " EUR")) {
				sum[code] += n
			}
		}
		for code, want := range cents(t, "x: "+strings.TrimSuffix(company, " EUR")) {
			if sum[code] != want {
				t.Errorf("%s over the segment rows: got %d, want %d", code, sum[code], want)
			}
		}
	})
	t.Run("by hierarchy node", func(t *testing.T) {
		m := setupManaged(t)
		company := levelsAsFigures(t, m.levels(t, ""))
		rows := m.nodeLevels(t, "")
		if got := strings.TrimPrefix(rows[1], "company: "); got != company {
			t.Errorf("the company: got %s, want the margin level report's %s", got, company)
		}
		sum := cents(t, strings.TrimSuffix(rows[2], " EUR"))                 // outside the root
		for code, n := range cents(t, strings.TrimSuffix(rows[3], " EUR")) { // the root, MGMT
			sum[code] += n
		}
		for code, want := range cents(t, "x: "+strings.TrimSuffix(company, " EUR")) {
			if sum[code] != want {
				t.Errorf("%s over the root and outside it: got %d, want %d", code, sum[code], want)
			}
		}
	})
}
