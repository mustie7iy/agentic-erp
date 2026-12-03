package collections_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// TestOutcomeOnTheWorklistOfABlockedCustomer (T76k × T76j, batch 108F's
// integration): the worklist read with a configured outcome's name still
// masks the name of a customer whose personal data is blocked (ADR-0079
// §11) and still filters by collector. The API refuses blocking a
// customer with open items (partner.open_items), so the block is set as
// a block from before an item loaded by migration would leave it.
func TestOutcomeOnTheWorklistOfABlockedCustomer(t *testing.T) {
	e := setupWith(t, withOutcomes)
	e.story(t)
	ruth, alex := e.Person(t, "Ruth Receivables"), e.Person(t, "Alex Payables")
	e.assign(t, e.north, ruth.ID)
	e.assign(t, e.south, alex.ID)
	e.Must(201, "POST", "/v1/customer-contacts", contactOf(e.DE, e.north, "2026-06-29T09:00:00Z", "callback", ""), "")
	pgtest.Exec(t, `UPDATE partner.business_partner SET personal_data_blocked_at = now(), status = 'blocked', version = version + 1 WHERE id = $1`, e.north)
	row := func(c caller, query string) string {
		t.Helper()
		got, _ := c.Must(200, "GET", "/v1/collection-worklist?legal_entity_id="+e.DE.String()+"&key_date="+keyDate+query, "", "")
		var rows []string
		for _, r := range objects(t, got, "items") {
			rows = append(rows, fmt.Sprintf("%v %v %v %v", r["customer_number"], r["customer_name"], r["collector_name"], r["last_contact_outcome_name"]))
		}
		return strings.Join(rows, ", ")
	}
	north := "BP70000002 [blocked] Ruth Receivables Call back requested"
	for _, c := range []struct {
		name, query, want string
		as                caller
	}{
		{"Ruth's own", "&collector=me", north, e.In(t).As(ruth)},
		{"Ruth's by id", "&collector=" + ruth.ID.String(), north, e.In(t)},
		{"Alex's by id", "&collector=" + alex.ID.String(), "BP70000001 Southwind Ltd Alex Payables <nil>", e.In(t)},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := row(c.as, c.query); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}
