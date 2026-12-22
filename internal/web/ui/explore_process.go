package ui

import (
	"context"
	"io"
	"slices"
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// ExploreProcess is the process map as asked: the company and the period,
// each date's error, then the map or what stands in its place, and the
// way to the event log's download.
type ExploreProcess struct {
	Companies []Option // by id, the one asked marked; nil: the companies could not be listed
	From, To  string
	FromError i18n.Key
	ToError   i18n.Key
	Invalid   bool
	Refusal   *Refusal
	Hint      i18n.Key
	Map       *ExploreProcessMap
	EventLog  string
}

// ExploreProcessMap is the API's process map of purchase to pay
// (getProcessMap, ADR-0080 As built T103b): the company's code and the
// period, its counts, its activities, which directly follows which, and
// its most frequent variants, in the API's order.
type ExploreProcessMap struct {
	Company                    string
	From, To                   time.Time
	Cases, OpenCases, Variants int32
	Activities                 []ExploreActivity
	Pairs                      []ExplorePair
	Paths                      []ExploreVariant
}

// ExploreActivity is an activity with its events and cases.
type ExploreActivity struct {
	Name          Label
	Events, Cases int32
}

// ExplorePair is an activity directly followed by another: how many
// times, and the median time between the two in whole seconds.
type ExplorePair struct {
	From, To Label
	Count    int32
	Median   int64
}

// ExploreVariant is a variant: its activities in order, its cases, those
// open, and its share of every case as the API rounded it.
type ExploreVariant struct {
	Activities  []Label
	Cases, Open int32
	Share       string
}

// ExploreActivities are the API's activities (ADR-0080) in the person's
// words; another is shown as the API names it.
var ExploreActivities = map[string]i18n.Key{
	"Create requisition": i18n.ExploreActCreateRequisition, "Submit requisition": i18n.ExploreActSubmitRequisition,
	"Approve requisition": i18n.ExploreActApproveRequisition, "Reject requisition": i18n.ExploreActRejectRequisition,
	"Source requisition": i18n.ExploreActSourceRequisition, "Reopen requisition": i18n.ExploreActReopenRequisition,
	"Create purchase order": i18n.ExploreActCreateOrder, "Submit purchase order": i18n.ExploreActSubmitOrder,
	"Release purchase order": i18n.ExploreActReleaseOrder, "Close purchase order": i18n.ExploreActCloseOrder,
	"Cancel purchase order": i18n.ExploreActCancelOrder, "Receive goods": i18n.ExploreActReceiveGoods, "Return goods": i18n.ExploreActReturnGoods,
	"Reverse goods receipt": i18n.ExploreActReverseReceipt, "Enter invoice": i18n.ExploreActEnterInvoice, "Post invoice": i18n.ExploreActPostInvoice,
	"Hold invoice": i18n.ExploreActHoldInvoice, "Release invoice": i18n.ExploreActReleaseInvoice, "Reverse invoice": i18n.ExploreActReverseInvoice,
	"Pay invoice": i18n.ExploreActPayInvoice,
}

// ExploreProcessMaps is the process map's page: the company and the period,
// the counts as tiles, then the activities, the transitions and the
// variants as tables, and the event log's download.
func ExploreProcessMaps(s Shell, e ExploreProcess) templ.Component {
	return Screen(s, exploreProcessPage(e))
}

// exploreProcessPage fills the dashboard.
func exploreProcessPage(e ExploreProcess) ds.DashboardPage {
	p := ds.DashboardPage{Header: ds.PageHeader{Title: ds.M(i18n.ExploreProcessTitle), Sub: ds.M(i18n.ExploreProcessLead)},
		Notice: exploreNotice(exploreProcessBar(e), e.Invalid, e.Refusal, e.Hint)}
	if e.Map == nil {
		return p
	}
	m := *e.Map
	p.Header.Actions = ds.Button{Label: ds.M(i18n.ExploreEventLog), Icon: "arrow-download", Href: e.EventLog, Attrs: templ.Attributes{"download": true}}
	p.Header.Facts = ds.Facts{Items: []ds.Fact{{Label: ds.M(i18n.ExploreCompany), Value: code(m.Company)},
		{Label: ds.M(i18n.ExploreProcessPeriod), Value: ds.Group(ds.Date(m.From), ds.Value(" – "), ds.Date(m.To))}}}
	p.Tiles = []ds.Stat{{Label: ds.M(i18n.ExploreCases), Value: number(m.Cases), Span: 4}, {Label: ds.M(i18n.ExploreOpenCases), Value: number(m.OpenCases), Span: 4},
		{Label: ds.M(i18n.ExploreVariants), Value: number(m.Variants), Span: 4}}
	p.Cards = []templ.Component{exploreFunnel(m),
		ds.Card{Title: ds.M(i18n.ExploreActivitiesTitle), Body: exploreActivities(m.Activities), Span: 12},
		ds.Card{Title: ds.M(i18n.ExplorePairsTitle), Body: explorePairs(m.Pairs), Foot: ds.Note{Body: ds.M(i18n.ExplorePairsNote), Muted: true}, Span: 12},
		ds.Card{Title: ds.M(i18n.ExploreVariantsTitle), Body: exploreVariants(m.Paths), Foot: ds.Note{Body: ds.M(i18n.ExploreVariantsNote, m.Variants), Muted: true},
			Span: 12},
	}
	return p
}

// exploreFunnel is how many cases reach each step of the most frequent
// variant, in its order, as a funnel (PO 11 Dec 2026, the design system's
// complex charts): a step's cases are every case with the activity,
// whatever its variant (the API's case count of the activity), so the
// funnel shows where cases fall away from the usual path. A step the
// variant repeats is counted once, at its first place; without a variant
// that has an activity, nothing.
func exploreFunnel(m ExploreProcessMap) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		if len(m.Paths) == 0 {
			return nil
		}
		f := ds.Funnel{Title: ds.M(i18n.ExploreFunnelTitle), Sub: ds.M(i18n.ExploreFunnelSub), Category: ds.M(i18n.ExploreActivity),
			Series: ds.M(i18n.ExploreCases), Share: ds.M(i18n.ExploreFunnelShare), Span: 12}
		var seen []Label
		for _, step := range m.Paths[0].Activities {
			if slices.ContainsFunc(seen, func(l Label) bool { return sameActivity(l, step) }) {
				continue
			}
			seen = append(seen, step)
			var cases int32
			for _, a := range m.Activities {
				if sameActivity(a.Name, step) {
					cases = a.Cases
				}
			}
			f.Steps = append(f.Steps, ds.Datum{Label: labelMsg(step).String(ctx), Value: int64(cases)})
		}
		return f.Render(ctx, w)
	})
}

// sameActivity reports whether two labels name one activity: by the
// catalog's key when the workspace knows it, else by the API's value.
func sameActivity(a, b Label) bool {
	if a.Key != "" || b.Key != "" {
		return a.Key == b.Key
	}
	return a.Raw == b.Raw
}

// exploreProcessBar is the company and the period, a plain GET form. The
// company is not offered when the companies could not be listed.
func exploreProcessBar(e ExploreProcess) ds.FilterBar {
	bar := ds.FilterBar{Action: ProcessMapsPath, Clear: ProcessMapsPath}
	if e.Companies != nil {
		bar.Fields = append(bar.Fields, reportSelect("process-company", FieldCompany, i18n.ExploreCompany, e.Companies, ""))
	}
	bar.Fields = append(bar.Fields, reportDate("process-from", FieldFrom, i18n.ExploreFrom, i18n.ExploreFromHint, e.From, e.FromError),
		reportDate("process-to", FieldTo, i18n.ExploreTo, i18n.ExploreToHint, e.To, e.ToError))
	return bar
}

// exploreActivities are the activities, the most events first.
func exploreActivities(in []ExploreActivity) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ExploreActivitiesTitle), Density: "compact", Empty: ds.Empty{Icon: "branch", Title: ds.M(i18n.ExploreProcessEmpty)},
		Columns: columns([]i18n.Key{i18n.ExploreActivity, i18n.ExploreEvents, i18n.ExploreCases}, i18n.ExploreEvents, i18n.ExploreCases)}
	for _, a := range in {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelMsg(a.Name), number(a.Events), number(a.Cases)}})
	}
	return t
}

// explorePairs are the transitions, the most frequent first.
func explorePairs(in []ExplorePair) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ExplorePairsTitle), Density: "compact", Empty: ds.Empty{Icon: "branch", Title: ds.M(i18n.ExploreProcessEmpty)},
		Columns: columns([]i18n.Key{i18n.ExploreFromActivity, i18n.ExploreToActivity, i18n.ExploreTimes, i18n.ExploreMedian}, i18n.ExploreTimes, i18n.ExploreMedian)}
	for _, pr := range in {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{labelMsg(pr.From), labelMsg(pr.To), number(pr.Count), exploreDuration(pr.Median)}})
	}
	return t
}

// exploreVariants are the most frequent variants, each its activities in
// order.
func exploreVariants(in []ExploreVariant) ds.Table {
	t := ds.Table{Caption: ds.M(i18n.ExploreVariantsTitle), Density: "compact", Empty: ds.Empty{Icon: "branch", Title: ds.M(i18n.ExploreProcessEmpty)},
		Columns: columns([]i18n.Key{i18n.ExploreVariant, i18n.ExploreCases, i18n.ExploreOpenCases, i18n.ExploreShare}, i18n.ExploreCases,
			i18n.ExploreOpenCases, i18n.ExploreShare)}
	for _, v := range in {
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{exploreVariant(v.Activities), number(v.Cases), number(v.Open),
			ds.M(i18n.ExploreSharePercent, v.Share)}})
	}
	return t
}

// exploreVariant is a variant's activities in order, or that its cases have
// none yet.
func exploreVariant(activities []Label) templ.Component {
	if len(activities) == 0 {
		return ds.M(i18n.ExploreNoActivity)
	}
	parts := make([]templ.Component, 0, 2*len(activities))
	for i, a := range activities {
		if i > 0 {
			parts = append(parts, ds.Value(" → "))
		}
		parts = append(parts, labelMsg(a))
	}
	return ds.Group(parts...)
}

// exploreDuration is a time in whole seconds as days and hours, hours
// and minutes, or seconds, whichever is the largest unit it reaches.
func exploreDuration(seconds int64) ds.Msg {
	const minute, hour, day = 60, 3600, 86400
	switch {
	case seconds >= day:
		return ds.M(i18n.ExploreDurationDays, seconds/day, seconds%day/hour)
	case seconds >= minute:
		return ds.M(i18n.ExploreDurationHours, seconds/hour, seconds%hour/minute)
	}
	return ds.M(i18n.ExploreDurationSeconds, seconds)
}
