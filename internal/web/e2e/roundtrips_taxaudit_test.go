package e2e

import (
	"fmt"
	"testing"

	"github.com/mustie7iy/agentic-erp/internal/app"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/platform/blobstore"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
)

// TestRoundTripsOfTaxAuditFiles: an FTA VAT Audit File of company 3000's
// FTA registration (fixture.TaxFiling's company, given a registration
// with the FTA beside its CRA one, as a tenant configures it) generated
// for the first half of 2026 (refused first for a period that ends
// before it starts, the dates kept). The file is queued: no writer runs
// in this suite, so it stays being written, which its page and the list
// say.
func TestRoundTripsOfTaxAuditFiles(t *testing.T) {
	endToEnd(t)
	withFTA := func(doc *config.Config) {
		fixture.TaxFiling(doc)
		co := doc.Company("3000")
		co.TaxRegistrations = append(co.TaxRegistrations, config.TaxRegistration{Code: "VATFTA", Authority: "FTA", Number: "100123456789003",
			ReturnType: "VAT201", Frequency: config.TaxQuarterly, FirstPeriodStart: "2026-01-01"})
	}
	f := fixture.NewWith(t, []fixture.Company{fixture.MapleCompany}, withFTA, append([]string{"tenancy.org.read", "tax.audit_file.read",
		"tax.audit_file.generate"}, fixture.TaxPermissions...)...)
	registration := f.TaxRegistration(t, "VATFTA")
	accountant := f.Person(t, "accountant")
	objects := blobstore.Dir{Root: t.TempDir()}
	s := stackWith(t, f.Tenant, accountant, func(cfg *app.Config) { cfg.Objects = objects })
	v := visiting(t, s)
	files := "/tax/registrations/" + registration.String() + "/audit-files"
	queued := func(t *testing.T) string {
		t.Helper()
		var out []string
		for _, it := range apiItems(t, s, accountant, "/v1/tax-audit-files?registration_id="+registration.String()) {
			out = append(out, fmt.Sprintf("%v to %v %v", it["from"], it["to"], it["status"]))
		}
		return fmt.Sprint(out)
	}
	roundTrip(t, v, trip{route: "POST /tax/registrations/{id}/audit-files", page: files, form: "audit-generate",
		wrong: map[string]string{"from": "2026-07-01", "to": "2026-06-30"}, field: "to", right: map[string]string{"from": "2026-01-01"},
		read: queued, want: "[2026-01-01 to 2026-06-30 queued]", done: "The file is being written. Reload the page to see when it is ready.",
		shown: []string{"VATFTA", "2026-06-30", "Being written"}, list: files, listed: []string{"2026-01-01", "Being written", "Requested by"}})
}
