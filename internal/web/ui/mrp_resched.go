package ui

import (
	"time"

	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// A planning run's rescheduling proposals on its page (V462; ADR-0084 As
// built V462, ADR-0085): for each open receipt of a material that is due
// after the day the plant needs it, or before it by more than the plan's
// tolerance, the day the run proposes. They inform a buyer and change no
// document, so the card has no action; the order or requisition is
// linked for a person who may read it.

// MrpReschedule is one proposal (MrpRunReschedule): the material by its
// number, what is proposed (Action) for which receipt (Kind, its
// document's Number, linked to Path when the person may read it, and the
// purchase order's Item, nil for a requisition), what it still brings in
// the material's base unit, the day it is due now and the day proposed,
// and the kind of the requirement due on that day, which sets it.
type MrpReschedule struct {
	Material          string
	Action, Kind      Label
	Number, Path      string
	Item              *int32
	Open              MrpQuantity
	Present, Proposed time.Time
	Requirement       Label
}

// mrpReschedTones are the tones of the proposals the catalog names: a
// receipt to chase stands out from one that may wait.
var mrpReschedTones = map[string]string{"bring_forward": ds.Warning, "push_out": ds.Info}

// mrpRescheduling is the card of the run's proposals: a row each, in the
// order the run gives them by material, and a note that they change
// nothing; said so when the run proposes none.
func mrpRescheduling(d MrpRunDoc) ds.Card {
	t := ds.Table{Caption: ds.M(i18n.MrpReschedTitle), Density: "compact",
		Columns: columns([]i18n.Key{i18n.MrpMaterial, i18n.MrpReschedReceipt, i18n.MrpReschedNumber, i18n.MrpReschedItem, i18n.MrpReschedOpen,
			i18n.MrpReschedPresent, i18n.MrpReschedProposed, i18n.MrpReschedAction, i18n.MrpReschedSetBy}, i18n.MrpReschedItem, i18n.MrpReschedOpen),
		Empty: ds.Empty{Icon: "calendar", Title: ds.M(i18n.MrpReschedEmpty)}}
	for _, r := range d.Reschedules {
		item := templ.Component(none)
		if r.Item != nil {
			item = ds.Count(*r.Item)
		}
		t.Rows = append(t.Rows, ds.Row{Cells: []templ.Component{ds.Code(r.Material), labelMsg(r.Kind), codeLink(r.Number, r.Path), item,
			quantity(r.Open.Value, r.Open.Unit), ds.Date(r.Present), ds.Date(r.Proposed), labelTag(r.Action, mrpReschedTones[r.Action.Raw]),
			labelMsg(r.Requirement)}})
	}
	card := ds.Card{Title: ds.M(i18n.MrpReschedTitle), Body: t}
	if len(d.Reschedules) > 0 {
		card.Foot = ds.Note{Body: ds.M(i18n.MrpReschedNote), Muted: true}
	}
	return card
}
