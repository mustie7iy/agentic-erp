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
	const north, northNames = "BP70000002 Ruth Receivables true", "[blocked] Call back requested"
	for _, c := range []struct {
		name, query, want, names string
		as                       pgtest.Actor
	}{
		{"Ruth's own", "&collector=me", north, northNames, ruth},
		{"Ruth's by id", "&collector=" + ruth.ID.String(), north, northNames, e.Tenant.Human},
		{"Alex's by id", "&collector=" + alex.ID.String(), "BP70000001 Alex Payables true", "Southwind Ltd <nil>", e.Tenant.Human},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, page := e.collectorsListed(t, e.In(t).As(c.as), c.query)
			if got != c.want {
				t.Errorf("customers and collectors: got %q, want %q", got, c.want)
			}
			var names []string
			for _, r := range objects(t, page, "items") {
				names = append(names, fmt.Sprintf("%v %v", r["customer_name"], r["last_contact_outcome_name"]))
			}
			if got := strings.Join(names, ", "); got != c.names {
				t.Errorf("customer names and last outcomes: got %q, want %q", got, c.names)
			}
		})
	}
}
