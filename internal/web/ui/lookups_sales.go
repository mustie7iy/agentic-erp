package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// The kinds of pick list the sales screens take besides lookups.go's
// (ADR-0087; the roll-out's second wave, lane ls): each one of the API's
// kinds, a row of the workspace's sources. All four are the tenant's.
const (
	LookupPriceGroup    = "price-group"    // the price groups a customer's sales data and a price record name
	LookupConditionType = "condition-type" // the condition types of price records
	LookupDeliveryBlock = "delivery-block" // the delivery blocks a sales order may carry
	LookupBatch         = "batch"          // the batch numbers in use, each once
)

// offered is the field with its pick list, as picked gives it; a field
// that searches its list, or chooses from it, no longer names the
// suggestions it took while it was typed (its own list), which stay with
// the field of a person who may not read the list.
func offered(f ds.Field, pick *ds.Pick) ds.Field {
	if pick != nil && !pick.Unread {
		f.Attrs = unlisted(f.Attrs)
	}
	return picked(f, pick)
}

// unlisted are the attributes without the suggestions' list.
func unlisted(attrs templ.Attributes) templ.Attributes {
	out := templ.Attributes{}
	for name, value := range attrs {
		if name != "list" {
			out[name] = value
		}
	}
	return out
}

// hinted is the field with its pick list and its hint kept: a hint that
// says what an empty field means holds for a drop-down as for a typed
// field. The suggestions it took while typed go as offered's do.
func hinted(f ds.Field, pick *ds.Pick) ds.Field {
	if pick != nil && !pick.Unread {
		f.Attrs = unlisted(f.Attrs)
	}
	f.Pick = pick
	return f
}
