package ds

import (
	"errors"
	"io"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/a-h/templ"
	templruntime "github.com/a-h/templ/runtime"
)

// TestSignedChartRenders: the gallery's signed chart draws, refuses a
// cancelled request, and gives back the error of every write that fails.
func TestSignedChartRenders(t *testing.T) {
	ctx := locale(t)
	size := templruntime.DefaultBufferSize
	// One byte: every write reaches the failing writer at once.
	templruntime.DefaultBufferSize = 1
	t.Cleanup(func() { templruntime.DefaultBufferSize = size })
	c := signedChartExhibit().View
	got := html(t, ctx, c)
	for _, want := range []string{`<figure class="erp-card erp-chart erp-col-6">`, "Balance at week end", "from 2026-11-02, AED",
		`aria-label="2026-W48: Balance (58,250.00) AED"`, `class="c-neg"`, `class="c1"`, ">W45<", "<td>2026-W48</td>", "View as table"} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q in it", got, want)
		}
	}
	cancelledRefused(t, c)
	// templ's generated code replaces nil children with none.
	if err := c.Render(templ.WithChildren(ctx, nil), io.Discard); err != nil {
		t.Errorf("render with nil children: %v", err)
	}
	for n := 0; ; n++ {
		if n > 5000 {
			t.Fatal("no render succeeded within 5000 writes")
		}
		var b templruntime.Buffer
		b.Reset(&failAfter{n: n})
		err := c.Render(ctx, &b)
		if err == nil {
			err = b.Flush()
		}
		if err == nil {
			break
		}
		if !errors.Is(err, errWrite) {
			t.Fatalf("write %d: got %v, want the write's error", n, err)
		}
	}
}

// TestSignedAxis: the axis holds the highest and the lowest value in
// steps of the bar chart's axis, with the zero line between them.
func TestSignedAxis(t *testing.T) {
	for name, tc := range map[string]struct {
		values []int64
		want   signedAxis
		zero   int
	}{
		"all zero":      {[]int64{0, 0}, signedAxis{1, 1, 0}, plotTop + plotH},
		"positive":      {[]int64{3, 521_000}, signedAxis{200_000, 3, 0}, plotTop + plotH},
		"negative":      {[]int64{-5, -40}, signedAxis{10, 0, 4}, plotTop},
		"both":          {[]int64{412_000, -131_000}, signedAxis{200_000, 3, 1}, plotTop + plotH*3/4},
		"beyond limits": {[]int64{math.MaxInt64, math.MinInt64}, signedAxis{500_000_000_000_000_000, 2, 2}, plotTop + plotH/2},
	} {
		t.Run(name, func(t *testing.T) {
			var points []SignedPoint
			for _, v := range tc.values {
				points = append(points, SignedPoint{Value: v})
			}
			got := axisOf(points)
			if got != tc.want {
				t.Errorf("axis: got %+v, want %+v", got, tc.want)
			}
			if got.zero() != tc.zero {
				t.Errorf("zero line: got %d, want %d", got.zero(), tc.zero)
			}
			for _, v := range tc.values {
				if l := got.length(v); l < 0 || l > plotH {
					t.Errorf("bar of %d: got %d long, want within the plot's %d", v, l, plotH)
				}
			}
		})
	}
	a := signedAxis{step: 100, up: 2, down: 2}
	for v, want := range map[int64]int{0: 0, 100: plotH / 4, -200: plotH / 2, 200: plotH / 2} {
		if got := a.length(v); got != want {
			t.Errorf("bar of %d: got %d long, want %d", v, got, want)
		}
	}
}

// coordinate is a number an SVG mark is placed or sized by.
var coordinate = regexp.MustCompile(` (?:x|y|x1|x2|y1|y2|width|height)="([^"]*)"`)

// TestSignedCharts: a signed chart draws its points with whole numbers
// inside the view box, whatever their size and sign; none draws nothing;
// a point without an exact amount says its whole number, one without an
// axis label its label.
func TestSignedCharts(t *testing.T) {
	ctx := locale(t)
	if got := html(t, ctx, SignedChart{Title: Raw("Balance")}); got != "" {
		t.Errorf("no points: got %q, want nothing", got)
	}
	for name, points := range map[string][]SignedPoint{
		"one": {{Label: "Jan", Value: 7}}, "zero": {{Label: "Jan"}, {Label: "Feb"}},
		"huge":     {{Label: "Jan", Value: math.MaxInt64}, {Label: "Feb", Value: math.MinInt64}, {Label: "Mar", Value: 1}},
		"negative": {{Label: "Jan", Value: 40}, {Label: "Feb", Value: -40, Exact: Money("-40.25", "")}},
		"many":     make([]SignedPoint, 40),
	} {
		t.Run(name, func(t *testing.T) {
			got := html(t, ctx, SignedChart{Title: Raw("Balance"), Category: Raw("Month"), Series: Raw("AED"), Points: points})
			marks := coordinate.FindAllStringSubmatch(got, -1)
			if len(marks) == 0 {
				t.Fatalf("got %q, want a drawing", got)
			}
			for _, m := range marks {
				if n, err := strconv.Atoi(m[1]); err != nil || n < 0 || n > chartW {
					t.Errorf("coordinate %s: got %q, want a whole number inside the view box", m[0], m[1])
				}
			}
		})
	}
	got := html(t, ctx, SignedChart{Title: Raw("Balance"), Category: Raw("Month"), Series: Raw("Net"),
		Points: []SignedPoint{{Label: "Jan", Value: -1250}, {Label: "Feb", Value: -40, Exact: Money("-40.25", "")}}})
	for _, want := range []string{`aria-label="Jan: Net (1,250)"`, `aria-label="Feb: Net (40.25)"`, ">Jan</text>", ">−40</text>"} {
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q in it", got, want)
		}
	}
}
