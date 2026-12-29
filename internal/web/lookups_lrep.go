package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The repeating fields (lane lrep: product owner 2026-12-29; ADR-0087).
// A posting's form names an item's serial numbers a field a number,
// each searched in the serial numbers' pick list. The three postings
// out of stock (a purchase order's issue, a stock transport order's
// goods issue and goods receipt) hold each number to the picker's rule
// (pickedEntry, through pickedOnce) before anything is sent: one that
// is no entry of the list read with the form's company is said on its
// line. A returns receipt takes a number the list does not hold, a unit
// the company never recorded (ADR-0087 As built, batch 155), and asks
// nothing of the list. A person who may not read the list types the
// numbers, a field a number, and the API judges them as before. The
// API takes the list of numbers it took when one field held them all.

// serialsSent are the serial numbers an item's fields hold, in their
// order: a field a number, in the capitals a serial number is written
// in; a field left empty names none.
func serialsSent(f url.Values, item int32) []ui.Picked {
	var out []ui.Picked
	for _, v := range f[ui.SerialField(item)] {
		if v = strings.ToUpper(strings.TrimSpace(v)); v != "" {
			out = append(out, ui.Picked{Value: v})
		}
	}
	return out
}

// serialNumbers are the serial numbers as the API takes them; nil when
// there are none, so that none are sent.
func serialNumbers(sent []ui.Picked) []string {
	var out []string
	for _, v := range sent {
		out = append(out, v.Value)
	}
	return out
}

// serialsListed holds each serial number to the picker's rule (listed:
// pickedOnce of the serial numbers' list), saying what is wrong on its
// line; it reports whether every one is an entry of the list.
func serialsListed(sent []ui.Picked, listed func(string) i18n.Key) bool {
	all := true
	for i := range sent {
		sent[i].Error = listed(sent[i].Value)
		all = all && sent[i].Error == ""
	}
	return all
}

// serialPicks is the serial numbers' pick list of a posting's form, as
// the request is answered: searched in the company (uuid.Nil: in every
// company the person may act in), with more empty lines when the form
// was sent by its button for more.
func (s *Server) serialPicks(r *http.Request, m me, company uuid.UUID) ui.SerialPicks {
	p := ui.SerialPicks{List: s.lookupOf(m, ui.LookupSerialNumber), More: askedMore(r)}
	if company != uuid.Nil {
		p.Company = company.String()
	}
	return p
}

// askedMore reports whether the form was sent by its button for more
// lines (ui.OpAdd): it is drawn again as sent, and nothing goes to the
// API.
func askedMore(r *http.Request) bool { return r.PostForm.Get(ui.FieldOp) == ui.OpAdd }
