package lookups_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/mustie7iy/agentic-erp/api"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/lookups"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The cross checks of batch 151 (ADR-0087 As built): every kind the
// contract names, the master data's among them, asked through the public
// operation with every provider registered as the server registers them.

// namedKinds are the pick lists the contract's listLookupEntries names.
func namedKinds(t *testing.T) []string {
	t.Helper()
	var spec struct {
		Paths map[string]struct {
			Get struct {
				Parameters []struct {
					Name   string `json:"name"`
					Schema struct {
						Kinds []string `json:"x-extensible-enum"`
					} `json:"schema"`
				} `json:"parameters"`
			} `json:"get"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(api.SpecJSON(), &spec); err != nil {
		t.Fatal(err)
	}
	for _, p := range spec.Paths["/v1/lookups/{kind}"].Get.Parameters {
		if p.Name == "kind" && len(p.Schema.Kinds) > 40 {
			return p.Schema.Kinds
		}
	}
	t.Fatal("the contract's listLookupEntries names no kinds")
	return nil
}

// perCompany are the kinds kept per company, as the contract's
// description says: asked without a company they are refused.
var perCompany = []string{"account", "asset", "cost_center", "expense_type", "fiscal_period", "fiscal_year", "house_bank", "input_tax_code",
	"internal_order", "internal_order_type", "journal_document_type", "output_tax_code", "payment_method", "plant", "purchasing_org", "sales_org",
	"storage_location", "tax_code", "tax_jurisdiction", "valuation_class"}

// items are a page's entries.
func items(t *testing.T, page map[string]any) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, it := range apitest.List(t, page, "items") {
		out = append(out, it.(map[string]any))
	}
	return out
}

// TestEveryKindIsServed: each kind the contract names answers a holder
// of both permissions for a company; a kind kept per company refuses a
// request without one (422 lookup.company_required on legal_entity_id)
// and every other answers the tenant's list; a holder of
// lookup.code.read alone is refused exactly the party kinds, and a
// person holding neither permission every kind, whatever full reads they
// hold; and another tenant's company is refused by every kind.
func TestEveryKindIsServed(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead, lookups.PartyRead)
	codes := fixture.New(t, lookups.CodeRead, "partner.supplier.read", "identity.access.read")
	none := fixture.New(t, "partner.supplier.read", "ledger.account.read", "materials.material.read", "tenancy.org.read", "identity.access.read")
	for _, kind := range namedKinds(t) {
		t.Run(kind, func(t *testing.T) {
			path := "/v1/lookups/" + kind
			page, _ := e.In(t).Must(http.StatusOK, "GET", path+"?legal_entity_id="+e.DE.String(), "", "")
			for _, it := range items(t, page) {
				if code, _ := it["code"].(string); code == "" || it["name"] == "" {
					t.Errorf("an entry: got %v, want a code and a name", it)
				}
				for field := range it {
					if !slices.Contains([]string{"id", "code", "name", "inactive"}, field) {
						t.Errorf("an entry shows %s, want nothing but id, code, name and inactive", field)
					}
				}
			}
			if slices.Contains(perCompany, kind) {
				p := e.In(t).Problem(http.StatusUnprocessableEntity, "lookup.company_required", "GET", path, "", "")
				if errs, _ := p["errors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["field"] != "legal_entity_id" {
					t.Errorf("without a company: got errors %v, want legal_entity_id named", p["errors"])
				}
			} else {
				e.In(t).Must(http.StatusOK, "GET", path, "", "")
			}
			e.In(t).Problem(http.StatusUnprocessableEntity, "request.reference_not_found", "GET", path+"?legal_entity_id="+codes.DE.String(), "", "")
			own := "?legal_entity_id=" + codes.DE.String()
			if slices.Contains(lookups.PartyKinds(), kind) {
				codes.In(t).Problem(http.StatusForbidden, "identity.permission_missing", "GET", path+own, "", "")
			} else {
				codes.In(t).Must(http.StatusOK, "GET", path+own, "", "")
			}
			none.In(t).Problem(http.StatusForbidden, "identity.permission_missing", "GET", path+"?legal_entity_id="+none.DE.String(), "", "")
		})
	}
}

// TestNoRowsOfAnotherTenant: what one tenant keeps is in no list another
// reads: a role, a supplier and the accounts named for the test are found by their own tenant and not by the other, by name or by
// code, and no id one tenant is answered is answered to the other.
func TestNoRowsOfAnotherTenant(t *testing.T) {
	e, other := fixture.New(t, lookups.CodeRead, lookups.PartyRead), fixture.New(t, lookups.CodeRead, lookups.PartyRead)
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), 'XTENANT', 'Xtenant role', 'active', $2, $2)`,
		e.Tenant.ID, e.Tenant.Human.ID)
	pgtest.Exec(t, `UPDATE partner.business_partner SET name = 'Xtenant supplier', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, e.Supplier)
	pgtest.Exec(t, `UPDATE ledger.gl_account SET name = 'Xtenant account', version = version + 1 WHERE tenant_id = $1`, e.Tenant.ID)
	for _, kind := range []string{"role", "supplier", "business_partner", "employee", "account"} {
		t.Run(kind, func(t *testing.T) {
			mine, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/"+kind+"?q=xtenant&legal_entity_id="+e.DE.String(), "", "")
			if len(items(t, mine)) == 0 {
				t.Fatal("the tenant's own entry: got none, want it found by its name")
			}
			theirs, _ := other.In(t).Must(http.StatusOK, "GET", "/v1/lookups/"+kind+"?q=xtenant&legal_entity_id="+other.DE.String(), "", "")
			if got := items(t, theirs); len(got) != 0 {
				t.Errorf("another tenant searching the name: got %v, want nothing", got)
			}
		})
	}
	ids := map[string]string{}
	for _, kind := range namedKinds(t) {
		page, _ := e.Must(http.StatusOK, "GET", "/v1/lookups/"+kind+"?page_size=500&legal_entity_id="+e.DE.String(), "", "")
		for _, it := range items(t, page) {
			if id, _ := it["id"].(string); id != "" {
				ids[id] = kind
			}
		}
	}
	if len(ids) < 10 {
		t.Fatalf("the tenant's entries with an id: got %d, want the fixture's master data", len(ids))
	}
	for _, kind := range namedKinds(t) {
		page, _ := other.Must(http.StatusOK, "GET", "/v1/lookups/"+kind+"?page_size=500&legal_entity_id="+other.DE.String(), "", "")
		for _, it := range items(t, page) {
			if id, _ := it["id"].(string); ids[id] != "" {
				t.Errorf("%s: another tenant is answered the id %s of the first tenant's %s", kind, id, ids[id])
			}
		}
	}
}

// walk reads a kind's list a page of size entries at a time and returns
// the codes in the order answered, with how many pages it took.
func walk(t *testing.T, c apitest.Client, path string, size string) (codes []string, pages int) {
	t.Helper()
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	token := ""
	for {
		page, _ := c.Must(http.StatusOK, "GET", "/v1/lookups/"+path+sep+"page_size="+size+token, "", "")
		pages++
		for _, it := range items(t, page) {
			codes = append(codes, it["code"].(string))
		}
		next, more := page["next_page_token"].(string)
		if !more {
			return codes, pages
		}
		if pages > 2000 {
			t.Fatalf("%s: more than 2000 pages, want the list to end", path)
		}
		token = "&page_token=" + url.QueryEscape(next)
	}
}

// TestPagesInByteOrder: a list read over several pages is the list read
// whole, each code once, in the byte order of the codes (a capital
// before every small letter, whatever the database's collation), for a
// kind of each family of providers: a table read with its prefix
// indexes, a table of the tenant's, a party kind, a list of every
// tenant's, a configuration's code list and a fixed list.
func TestPagesInByteOrder(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead, lookups.PartyRead)
	for _, code := range []string{"Zeta", "alpha", "Beta", "_under", "a_b", "aB"} {
		pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), $2, $2, 'active', $3, $3)`,
			e.Tenant.ID, code, e.Tenant.Human.ID)
	}
	for _, number := range []string{"S-0002", "S-0001", "S-0010"} {
		e.NewSupplier(t, number)
	}
	de := "legal_entity_id=" + e.DE.String()
	for _, c := range []struct{ name, path, size string }{
		{"the tenant's roles, codes in both cases", "role", "2"},
		{"a company's accounts", "account?" + de, "3"},
		{"the suppliers", "supplier", "2"},
		{"the currencies", "currency", "5"},
		{"the permission catalog", "permission", "150"},
		{"a company's tax codes, from the configuration", "tax_code?" + de, "1"},
		{"the tenant's payment terms, from the configuration", "payment_term", "1"},
		{"the credit note reasons, a fixed list", "credit_note_reason", "3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			whole, _ := walk(t, e.In(t), c.path, "500")
			paged, pages := walk(t, e.In(t), c.path, c.size)
			if pages < 2 {
				t.Fatalf("got the list in %d page, want more than one read", pages)
			}
			if !slices.Equal(paged, whole) {
				t.Errorf("paged: got %v, want the whole list %v", paged, whole)
			}
			for i := 1; i < len(paged); i++ {
				if paged[i-1] >= paged[i] {
					t.Errorf("order: got %q before %q, want ascending bytes, each code once", paged[i-1], paged[i])
				}
			}
		})
	}
	roles, _ := walk(t, e.Client, "role", "500")
	at := func(code string) int { return slices.Index(roles, code) }
	if at("Zeta") < 0 || at("alpha") < 0 || at("Zeta") > at("_under") || at("_under") > at("aB") || at("aB") > at("a_b") || at("a_b") > at("alpha") {
		t.Errorf("the roles: got %v, want Beta and Zeta before _under before aB, a_b and alpha, as bytes sort", roles)
	}
}

// TestInactiveIsMarked: an entry that is no longer active stays in its
// list, marked inactive, and an active one carries no mark: a role
// switched off, a supplier blocked, an account blocked for posting in
// the company.
func TestInactiveIsMarked(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead, lookups.PartyRead)
	pgtest.Exec(t, `INSERT INTO identity.role (tenant_id, id, code, name, status, created_by, updated_by) VALUES ($1, gen_random_uuid(), 'OLDROLE', 'Old role', 'inactive', $2, $2)`,
		e.Tenant.ID, e.Tenant.Human.ID)
	pgtest.Exec(t, `UPDATE partner.business_partner SET status = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, e.Vendor)
	account := e.Account(t, "2000", "400000")
	pgtest.Exec(t, `UPDATE ledger.company_account SET is_posting_blocked = true, version = version + 1 WHERE tenant_id = $1 AND legal_entity_id = $2 AND account_id = $3`,
		e.Tenant.ID, e.DE, account)
	de := "legal_entity_id=" + e.DE.String()
	for _, c := range []struct{ name, path, id string }{
		{"a role switched off", "role?q=OLDROLE", ""},
		{"a supplier blocked", "supplier", e.Vendor.String()},
		{"an account blocked for posting", "account?q=400000&" + de, account.String()},
	} {
		t.Run(c.name, func(t *testing.T) {
			page, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/"+c.path, "", "")
			marked, plain := 0, 0
			for _, it := range items(t, page) {
				switch {
				case c.id != "" && it["id"] != c.id:
					if _, has := it["inactive"]; has {
						t.Errorf("an active entry %v: got it marked, want no mark", it)
					}
					plain++
				case it["inactive"] == true:
					marked++
				}
			}
			if marked != 1 {
				t.Errorf("got %d entries marked inactive in %v, want the one, listed and marked", marked, page["items"])
			}
			if c.id != "" && c.path == "supplier" && plain == 0 {
				t.Error("got no active supplier beside the blocked one, want both listed")
			}
		})
	}
}
