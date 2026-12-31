package lookups_test

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/config"
	"github.com/mustie7iy/agentic-erp/internal/lookups"
	"github.com/mustie7iy/agentic-erp/internal/platform/fixture"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// The cross checks of batch 151 (ADR-0087 As built): every kind the
// contract names, the master data's among them, asked through the public
// operation with every provider registered as the server registers them.

// perCompany are the kinds kept per company, written out here as the
// contract's description names them: asked without a company they are
// refused. A kind flagged otherwise than this list fails the test.
var perCompany = []string{"account", "asset", "cost_center", "expense_type", "fiscal_period", "fiscal_year", "house_bank", "input_tax_code",
	"internal_order", "internal_order_type", "journal_document_type", "output_tax_code", "payment_method", "plant", "purchasing_org", "sales_org",
	"storage_location", "tax_code", "tax_jurisdiction", "valuation_class"}

// perGroup are the kinds kept per consolidation group, written out here
// as the contract's description names them: asked without a group they
// are refused.
var perGroup = []string{"group_fiscal_period", "group_fiscal_year"}

// grouped is a tenant whose configuration holds the consolidation group
// ACME (company 2000 the parent of 1000) and asset classes, so that the
// kinds read from them have entries.
func grouped(t *testing.T, permissions ...string) fixture.Env {
	t.Helper()
	return fixture.NewWith(t, nil, func(doc *config.Config) {
		fixture.AssetClasses(doc)
		fixture.Consolidation(doc)
	}, permissions...)
}

// fieldsOf are an entry's fields: a tax number scheme's say besides which
// country and region give the number and which is offered first (ADR-0088).
func fieldsOf(kind string) []string {
	fields := []string{"id", "code", "name", "inactive"}
	if kind == "tax_number_scheme" {
		fields = append(fields, "country_code", "region", "is_default")
	}
	return fields
}

// ofGroup is the query naming the tenant's consolidation group, which a
// kind of another scope ignores.
const ofGroup = "&group_code=ACME"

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
// and every other answers the tenant's list, a kind kept per
// consolidation group when the group is named (422 lookup.group_required
// on group_code without one); a holder of
// lookup.code.read alone is refused exactly the party kinds, and a
// person holding neither permission every kind, whatever full reads they
// hold; and another tenant's company is refused by every kind.
func TestEveryKindIsServed(t *testing.T) {
	e := grouped(t, lookups.CodeRead, lookups.PartyRead)
	codes := grouped(t, lookups.CodeRead, "partner.supplier.read", "identity.access.read")
	none := fixture.New(t, "partner.supplier.read", "ledger.account.read", "materials.material.read", "tenancy.org.read", "identity.access.read")
	for _, kind := range apitest.LookupKinds(t) {
		t.Run(kind, func(t *testing.T) {
			path := "/v1/lookups/" + kind
			page, _ := e.In(t).Must(http.StatusOK, "GET", path+"?legal_entity_id="+e.DE.String()+ofGroup, "", "")
			for _, it := range items(t, page) {
				if code, _ := it["code"].(string); code == "" || it["name"] == "" {
					t.Errorf("an entry: got %v, want a code and a name", it)
				}
				for field := range it {
					if !slices.Contains(fieldsOf(kind), field) {
						t.Errorf("an entry shows %s, want nothing but %v", field, fieldsOf(kind))
					}
				}
			}
			switch {
			case slices.Contains(perCompany, kind):
				p := e.In(t).Problem(http.StatusUnprocessableEntity, "lookup.company_required", "GET", path+"?"+ofGroup[1:], "", "")
				if errs, _ := p["errors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["field"] != "legal_entity_id" {
					t.Errorf("without a company: got errors %v, want legal_entity_id named", p["errors"])
				}
			case slices.Contains(perGroup, kind):
				p := e.In(t).Problem(http.StatusUnprocessableEntity, "lookup.group_required", "GET", path+"?legal_entity_id="+e.DE.String(), "", "")
				if errs, _ := p["errors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["field"] != "group_code" {
					t.Errorf("without a group: got errors %v, want group_code named", p["errors"])
				}
				e.In(t).Must(http.StatusOK, "GET", path+"?"+ofGroup[1:], "", "")
			default:
				e.In(t).Must(http.StatusOK, "GET", path, "", "")
			}
			e.In(t).Problem(http.StatusUnprocessableEntity, "request.reference_not_found", "GET", path+"?legal_entity_id="+codes.DE.String()+ofGroup, "", "")
			own := "?legal_entity_id=" + codes.DE.String() + ofGroup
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
	e, other := grouped(t, lookups.CodeRead, lookups.PartyRead), grouped(t, lookups.CodeRead, lookups.PartyRead)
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
	// The kinds read from the configuration carry no id: a tenant whose
	// configuration has no asset classes and no group chart is answered
	// none of the first tenant's (batch 155, review).
	plain := fixture.NewWith(t, nil, func(*config.Config) {}, lookups.CodeRead)
	for _, kind := range []string{"asset_class", "group_account"} {
		t.Run(kind, func(t *testing.T) {
			mine, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/"+kind, "", "")
			if len(items(t, mine)) == 0 {
				t.Fatal("the tenant's own configuration: got no entry, want its list")
			}
			theirs, _ := plain.In(t).Must(http.StatusOK, "GET", "/v1/lookups/"+kind, "", "")
			if got := items(t, theirs); len(got) != 0 {
				t.Errorf("a tenant whose configuration has none: got %v, want nothing of another tenant's", got)
			}
		})
	}
	ids := map[string]string{}
	for _, kind := range apitest.LookupKinds(t) {
		page, _ := e.Must(http.StatusOK, "GET", "/v1/lookups/"+kind+"?page_size=500&legal_entity_id="+e.DE.String()+ofGroup, "", "")
		for _, it := range items(t, page) {
			if id, _ := it["id"].(string); id != "" {
				ids[id] = kind
			}
		}
	}
	if len(ids) < 10 {
		t.Fatalf("the tenant's entries with an id: got %d, want the fixture's master data", len(ids))
	}
	for _, kind := range apitest.LookupKinds(t) {
		page, _ := other.Must(http.StatusOK, "GET", "/v1/lookups/"+kind+"?page_size=500&legal_entity_id="+other.DE.String()+ofGroup, "", "")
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

// codesOf are a page's codes, in the order answered.
func codesOf(t *testing.T, page map[string]any) []string {
	t.Helper()
	out := []string{}
	for _, it := range items(t, page) {
		out = append(out, it["code"].(string))
	}
	return out
}

// TestGroupKinds (ADR-0087 As built, lane lkk): the years and the regular
// periods of a consolidation group are its parent's in the leading
// ledger, read by a holder of lookup.code.read alone and never flagged
// inactive; a group the configuration does not have and one whose
// members the caller may not all act in are answered alike as missing;
// and the group chart and the asset classes are the tenant's.
func TestGroupKinds(t *testing.T) {
	e := grouped(t, lookups.CodeRead)
	parent := "legal_entity_id=" + e.DE.String()
	t.Run("a group's fiscal years", func(t *testing.T) {
		page, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/group_fiscal_year?group_code=ACME", "", "")
		years := codesOf(t, page)
		own, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/fiscal_year?"+parent, "", "")
		if len(years) == 0 || !slices.Equal(years, codesOf(t, own)) {
			t.Errorf("years: got %v, want the parent's fiscal years %v", years, codesOf(t, own))
		}
		for _, it := range items(t, page) {
			if _, flagged := it["inactive"]; flagged {
				t.Errorf("year %v: flagged inactive, want none flagged: a run consolidates a closed period", it["code"])
			}
		}
	})
	t.Run("a group's periods", func(t *testing.T) {
		year := strconv.Itoa(fixture.Years()[0])
		page, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/group_fiscal_period?group_code=ACME&q="+year+"-", "", "")
		var want []string
		for p := 1; p <= 12; p++ {
			want = append(want, fmt.Sprintf("%s-%02d", year, p))
		}
		if got := codesOf(t, page); !slices.Equal(got, want) {
			t.Errorf("periods of %s: got %v, want the twelve regular periods %v", year, got, want)
		}
		first, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/group_fiscal_period?group_code=ACME&page_size=5", "", "")
		token := url.QueryEscape(apitest.String(t, first, "next_page_token"))
		second, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/group_fiscal_period?group_code=ACME&page_size=5&page_token="+token, "", "")
		if a, b := codesOf(t, first), codesOf(t, second); len(a) != 5 || len(b) != 5 || a[4] >= b[0] {
			t.Errorf("pages: got %v then %v, want five and the next five", a, b)
		}
	})
	t.Run("a group that cannot be read", func(t *testing.T) {
		clerk := e.Reader(t, "German clerk", e.DE)
		missing := e.In(t).Problem(http.StatusUnprocessableEntity, "request.reference_not_found", "GET", "/v1/lookups/group_fiscal_year?group_code=NOPE", "", "")
		hidden := e.As(clerk).In(t).Problem(http.StatusUnprocessableEntity, "request.reference_not_found", "GET", "/v1/lookups/group_fiscal_year?group_code=ACME", "", "")
		if missing["detail"] != hidden["detail"] || fmt.Sprint(missing["errors"]) != fmt.Sprint(hidden["errors"]) {
			t.Errorf("a missing group %v and one the caller may not see whole %v: want the same answer", missing, hidden)
		}
		if errs, _ := hidden["errors"].([]any); len(errs) != 1 || errs[0].(map[string]any)["field"] != "group_code" {
			t.Errorf("errors: got %v, want group_code named", hidden["errors"])
		}
		e.In(t).Problem(http.StatusBadRequest, "request.invalid_parameter", "GET", "/v1/lookups/group_fiscal_year?group_code=acme", "", "")
	})
	t.Run("the group chart", func(t *testing.T) {
		page, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/group_account?q=currency", "", "")
		if got := items(t, page); len(got) != 1 || got[0]["code"] != "G3900" || got[0]["name"] != "Currency translation reserve" {
			t.Errorf("searched by a name: got %v, want G3900 Currency translation reserve", got)
		}
		whole, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/group_account?page_size=500", "", "")
		if got := len(items(t, whole)); got != len(fixture.GroupAccounts) {
			t.Errorf("accounts: got %d, want the chart's %d", got, len(fixture.GroupAccounts))
		}
	})
	t.Run("the asset classes", func(t *testing.T) {
		page, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/asset_class", "", "")
		if got := len(items(t, page)); got != 3 {
			t.Errorf("classes: got %d, want the configuration's three", got)
		}
	})
}

// TestItemKeys (ADR-0087 As built, lane lkk): an item key is a material's
// number, an active catalog item's key or a price record's, each once: a
// material's number named by its description, whichever else names the
// key, and another key by itself; the keys of a company are its own and
// the tenant's materials; no entry carries an id.
func TestItemKeys(t *testing.T) {
	e := fixture.New(t, lookups.CodeRead)
	pgtest.Unguarded(t, `INSERT INTO materials.material (tenant_id, id, number, legal_entity_id, description, base_uom_code, material_type, material_group, status,
			created_by, updated_by, number_norm, description_norm)
		VALUES ($1, gen_random_uuid(), 'IK-MAT', $3, 'Key widget', 'EA', 'finished_good', 'G1', 'active', $2, $2, 'IK-MAT', 'KEY WIDGET')`,
		e.Tenant.ID, e.Tenant.Human.ID, e.US)
	pgtest.Exec(t, `INSERT INTO sales.price (tenant_id, id, legal_entity_id, item_key, uom_code, currency, unit_price, price_unit, valid_from, created_by)
		SELECT $1, gen_random_uuid(), p.company, p.key, 'EA', 'USD', 100, 1, '2026-01-01', $2 FROM unnest($3::uuid[], $4::text[]) AS p(company, key)`,
		e.Tenant.ID, e.Tenant.Human.ID, []uuid.UUID{e.US, e.US, e.DE}, []string{"IK-MAT", "IK-SERVICE", "IK-GERMAN"})
	pgtest.Exec(t, `INSERT INTO procurement.catalog_item (tenant_id, id, legal_entity_id, supplier_id, item_key, description, uom_code, currency, unit_price, created_by, updated_by)
		VALUES ($1, gen_random_uuid(), $3, $4, 'IK-CATALOG', 'A supplier''s wording', 'EA', 'USD', 100, $2, $2),
			($1, gen_random_uuid(), $3, $4, 'IK-SERVICE', 'Service, as the supplier calls it', 'EA', 'USD', 100, $2, $2)`,
		e.Tenant.ID, e.Tenant.Human.ID, e.US, e.Supplier)
	for _, c := range []struct{ name, query, want string }{
		{"a company's keys", "q=IK-&legal_entity_id=" + e.US.String(), "IK-CATALOG=IK-CATALOG; IK-MAT=Key widget; IK-SERVICE=IK-SERVICE"},
		{"another company's", "q=ik-&legal_entity_id=" + e.DE.String(), "IK-GERMAN=IK-GERMAN; IK-MAT=Key widget"},
		{"the tenant's", "q=IK-", "IK-CATALOG=IK-CATALOG; IK-GERMAN=IK-GERMAN; IK-MAT=Key widget; IK-SERVICE=IK-SERVICE"},
		{"by a material's description", "q=key+wid", "IK-MAT=Key widget"},
	} {
		t.Run(c.name, func(t *testing.T) {
			page, _ := e.In(t).Must(http.StatusOK, "GET", "/v1/lookups/item_key?"+c.query, "", "")
			var got []string
			for _, it := range items(t, page) {
				got = append(got, fmt.Sprintf("%v=%v", it["code"], it["name"]))
				if _, has := it["id"]; has {
					t.Errorf("%v: got an id, want none: a form sends the key", it["code"])
				}
			}
			if strings.Join(got, "; ") != c.want {
				t.Errorf("keys: got %q, want %q", strings.Join(got, "; "), c.want)
			}
		})
	}
	t.Run("paged", func(t *testing.T) {
		whole, _ := walk(t, e.In(t), "item_key?q=IK-", "500")
		paged, pages := walk(t, e.In(t), "item_key?q=IK-", "1")
		if pages < 4 || !slices.Equal(paged, whole) {
			t.Errorf("paged: got %v in %d pages, want the whole list %v a key a page", paged, pages, whole)
		}
	})
}
