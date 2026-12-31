package partner_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/partner"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
)

const schemesPath = "/v1/tax-number-schemes"

// seeded is the product owner's list of 2026-12-30: code, country, region,
// name, default, pattern and what a mismatch is.
var seeded = []string{
	`AE_CT_TRN|AE||Corporate Tax TRN|false|^\d{15}$|error`,
	`AE_EXCISE_TRN|AE||Excise Tax TRN|false||error`,
	`AE_TIN|AE||TIN (e-invoicing)|false|^\d{10}$|error`,
	`AE_VAT_TRN|AE||VAT TRN|true|^\d{15}$|error`,
	`CA_BN|CA||Business Number|false|^\d{9}$|error`,
	`CA_GST_HST|CA||GST/HST number|true|^\d{9}RT\d{4}$|error`,
	`CA_PST_BC|CA|BC|PST number (British Columbia)|false|^PST\d{8}$|error`,
	`CA_PST_SK|CA|SK|PST number (Saskatchewan)|false|^\d{7}$|warning`,
	`CA_QST|CA|QC|QST number|false|^(\d{10}TQ\d{4}|NR\d{8}|\d{9})$|warning`,
	`CA_RST_MB|CA|MB|RST number (Manitoba)|false|^(\d{7}|\d{9}MT\d{4})$|warning`,
}

func text(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func schemesOf(t *testing.T, page map[string]any) []string {
	t.Helper()
	var out []string
	for _, it := range apitest.List(t, page, "items") {
		s := it.(map[string]any)
		out = append(out, strings.Join([]string{text(s["code"]), text(s["country_code"]), text(s["region"]), text(s["name"]), text(s["is_default"]),
			text(s["pattern"]), text(s["on_mismatch"])}, "|"))
	}
	return out
}

func schemesEnv(t *testing.T) env {
	t.Helper()
	e := setup(t)
	e.ten.Grant(t, "config.version.read", e.ten.Human)
	e.ten.Grant(t, "partner.tax_scheme.manage", e.ten.Human)
	return e
}

// scheme is the tenant's scheme with the code and its ETag.
func (e env) scheme(t *testing.T, code string) (map[string]any, string) {
	t.Helper()
	page, _ := e.in(t).Must(200, "GET", schemesPath, "", "")
	for _, it := range apitest.List(t, page, "items") {
		if s := it.(map[string]any); s["code"] == code {
			return e.in(t).Must(200, "GET", schemesPath+"/"+id(s), "", "")
		}
	}
	t.Fatalf("scheme %s: got none, want it in the list", code)
	return nil, ""
}

// TestTaxNumberSchemes: a tenant starts with the product owner's ten
// schemes, and its administrators add, change, deactivate and take back a
// scheme, each audited and published; the list is filtered and paged.
func TestTaxNumberSchemes(t *testing.T) {
	e := schemesEnv(t)
	all, _ := e.Must(200, "GET", schemesPath, "", "")
	if got := schemesOf(t, all); !slices.Equal(got, seeded) {
		t.Errorf("the seeded schemes:\ngot  %s\nwant %s", strings.Join(got, "\n     "), strings.Join(seeded, "\n     "))
	}
	uae, _ := e.Must(200, "GET", schemesPath+"?country_code=AE&page_size=3", "", "")
	if got := schemesOf(t, uae); !slices.Equal(got, seeded[:3]) {
		t.Errorf("the first three of the UAE: got %v, want %v", got, seeded[:3])
	}
	next, _ := e.Must(200, "GET", schemesPath+"?country_code=AE&page_size=3&page_token="+text(uae["next_page_token"]), "", "")
	if got := schemesOf(t, next); !slices.Equal(got, seeded[3:4]) {
		t.Errorf("the UAE's second page: got %v, want %v", got, seeded[3:4])
	}

	s, tag := e.Must(201, "POST", schemesPath, `{"code": "DE_VAT", "country_code": "DE", "name": " VAT identification number ", "is_default": true, "pattern": "^DE\\d{9}$"}`, "")
	if tag != `"1"` || s["name"] != "VAT identification number" || s["on_mismatch"] != "error" || s["is_active"] != true {
		t.Errorf("created: got %v with ETag %s, want it active, named, refusing a mismatch, at version 1", s, tag)
	}
	path := schemesPath + "/" + id(s)
	s, tag = e.Must(200, "PATCH", path, `{"region": "BE", "pattern": null, "on_mismatch": "warning", "is_active": false}`, tag)
	if s["region"] != "BE" || s["pattern"] != nil || s["on_mismatch"] != "warning" || s["is_active"] != false || s["version"] != float64(2) {
		t.Errorf("changed: got %v, want region BE, no pattern, a warning, inactive, version 2", s)
	}
	for query, want := range map[string]int{"?is_active=false": 1, "?is_active=true": 10, "?is_active=true&country_code=DE": 0} {
		page, _ := e.Must(200, "GET", schemesPath+query, "", "")
		if got := len(apitest.List(t, page, "items")); got != want {
			t.Errorf("schemes %s: got %d, want %d", query, got, want)
		}
	}
	s, _ = e.Must(200, "PATCH", path, `{"region": null, "is_active": true}`, tag)
	if s["region"] != nil || s["is_active"] != true {
		t.Errorf("taken back: got %v, want it active without a region", s)
	}
	published := e.events(t, "tax_number_scheme_changed")
	if len(published) != 3 {
		t.Fatalf("published: got %d, want 3 (the seed is not published)", len(published))
	}
	if ev := published[1]; ev["code"] != "DE_VAT" || ev["is_active"] != false || ev["pattern"] != nil || ev["version"] != float64(2) {
		t.Errorf("the change published: got %v, want DE_VAT inactive without a pattern at version 2", ev)
	}

	rows, _ := pgtest.Admin(t).Query(context.Background(), `SELECT action FROM audit.audit_event WHERE tenant_id = $1 AND object_id = $2 ORDER BY occurred_at`, e.ten.ID, id(s))
	trail, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	if want := "partner.tax_number_scheme.create partner.tax_number_scheme.update partner.tax_number_scheme.update"; strings.Join(trail, " ") != want {
		t.Errorf("audit trail: got %v, want %s", trail, want)
	}
}

// TestTaxNumberSchemeRefusals: what the list refuses, and who.
func TestTaxNumberSchemeRefusals(t *testing.T) {
	e := schemesEnv(t)
	bn, bnTag := e.scheme(t, "CA_BN")
	path := schemesPath + "/" + id(bn)
	body := func(more string) string { return `{"code": "DE_VAT", "country_code": "DE", "name": "VAT"` + more + `}` }
	for name, c := range map[string]struct {
		status             int
		code, method, path string
		body, tag          string
	}{
		"a code that exists":         {409, "partner.tax_scheme_taken", "POST", schemesPath, `{"code": "CA_BN", "country_code": "CA", "name": "Again"}`, ""},
		"another country's code":     {422, "partner.tax_scheme_country_mismatch", "POST", schemesPath, `{"code": "DE_VAT", "country_code": "FR", "name": "VAT"}`, ""},
		"an unknown country":         {422, "partner.unknown_country", "POST", schemesPath, `{"code": "XX_VAT", "country_code": "XX", "name": "VAT"}`, ""},
		"a blank name":               {422, "request.validation_failed", "POST", schemesPath, `{"code": "DE_VAT", "country_code": "DE", "name": "  "}`, ""},
		"an unknown setting":         {422, "partner.unknown_mismatch_setting", "POST", schemesPath, body(`, "on_mismatch": "ignore"`), ""},
		"a pattern that is none":     {422, "partner.invalid_tax_scheme_pattern", "POST", schemesPath, body(`, "pattern": "^[0-9"`), ""},
		"an unclosed quotation":      {422, "partner.invalid_tax_scheme_pattern", "POST", schemesPath, body(`, "pattern": "\\Qabc"`), ""},
		"an unbalanced parenthesis":  {422, "partner.invalid_tax_scheme_pattern", "POST", schemesPath, body(`, "pattern": "a)(b"`), ""},
		"a second default":           {409, "partner.tax_scheme_default_taken", "PATCH", path, `{"is_default": true}`, bnTag},
		"nothing to change":          {422, "partner.nothing_to_change", "PATCH", path, `{"name": "Business Number"}`, bnTag},
		"a change to a bad pattern":  {422, "partner.invalid_tax_scheme_pattern", "PATCH", path, `{"pattern": "("}`, bnTag},
		"a version changed since":    {412, "request.version_mismatch", "PATCH", path, `{"name": "BN"}`, `"7"`},
		"an unknown scheme's change": {404, "request.not_found", "PATCH", schemesPath + "/" + uuid.NewString(), `{"name": "BN"}`, `"1"`},
		"an unknown scheme":          {404, "request.not_found", "GET", schemesPath + "/" + uuid.NewString(), "", ""},
	} {
		t.Run(name, func(t *testing.T) { e.in(t).Problem(c.status, c.code, c.method, c.path, c.body, c.tag) })
	}
	t.Run("a caller without the permission", func(t *testing.T) {
		other := setup(t)
		other.Problem(403, "identity.permission_missing", "GET", schemesPath, "", "")
		other.Problem(403, "identity.permission_missing", "POST", schemesPath, body(""), "")
	})
	t.Run("another tenant's scheme", func(t *testing.T) {
		schemesEnv(t).Problem(404, "request.not_found", "GET", path, "", "")
	})
}

// supplierWith is the body of a supplier with the tax numbers, scheme and
// value in turn.
func (e env) supplierWith(name string, taxes ...string) string {
	var list []string
	for i := 0; i < len(taxes); i += 2 {
		list = append(list, fmt.Sprintf(`{"scheme": %q, "value": %q}`, taxes[i], taxes[i+1]))
	}
	return fmt.Sprintf(`{"kind": "organization", "name": %q, "country_code": "CA", "roles": ["supplier"], "reason": "Onboarding",
		"supplier_companies": [{"legal_entity_id": %q, "reconciliation_account_id": %q, "payment_term_code": "NT30"}], "tax_identifiers": [%s]}`,
		name, e.le, e.recon, strings.Join(list, ", "))
}

// taxesOf are a partner's tax numbers as scheme:last4, "!" for a
// non-resident registration.
func taxesOf(t *testing.T, p map[string]any) string {
	t.Helper()
	var out []string
	for _, it := range apitest.List(t, p, "tax_identifiers") {
		x := it.(map[string]any)
		s := text(x["scheme"]) + ":" + text(x["value_last4"])
		if x["non_resident_registration"] == true {
			s += "!"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// TestTaxNumbers: a partner holds one number a scheme, checked against the
// scheme's pattern once its spaces and hyphens are removed and its letters
// put in capitals; no number creates another, and none is required.
func TestTaxNumbers(t *testing.T) {
	e := schemesEnv(t)
	for name, c := range map[string]struct {
		taxes []string
		want  string
	}{
		"none": {nil, ""},
		"a Québec supplier with GST/HST and QST": {[]string{"CA_GST_HST", "123456789RT0001", "CA_QST", "1234567890TQ0001"}, "CA_GST_HST:0001 CA_QST:0001"},
		"a VAT TRN creates no TIN":               {[]string{"AE_VAT_TRN", "100-1234 5678 9003"}, "AE_VAT_TRN:9003"},
		"leading zeros and small letters":        {[]string{"CA_GST_HST", " 000 012\u2011345 rt0001"}, "CA_GST_HST:0001"},
		"a scheme without a pattern":             {[]string{"AE_EXCISE_TRN", "1"}, "AE_EXCISE_TRN:1"},
	} {
		t.Run(name, func(t *testing.T) {
			p, c2 := e.in(t).create(t, e.supplierWith(name, c.taxes...))
			if got := taxesOf(t, p); got != c.want {
				t.Errorf("tax numbers: got %s, want %s", got, c.want)
			}
			if w := apitest.List(t, c2, "warnings"); len(w) != 0 {
				t.Errorf("warnings: got %v, want none", w)
			}
		})
	}
	t.Run("stored as normalised", func(t *testing.T) {
		p, _ := e.in(t).create(t, e.supplierWith("Zeros", "CA_BN", "00-12 345-67"))
		var print string
		if err := pgtest.Admin(t).QueryRow(context.Background(), `SELECT value_fingerprint FROM partner.tax_identifier WHERE partner_id = $1`, id(p)).Scan(&print); err != nil {
			t.Fatal(err)
		}
		if want := apitest.Fingerprint(t, e.ten.ID, "001234567"); print != want {
			t.Errorf("the stored number: got another than 001234567")
		}
		for _, asked := range []string{"001234567", "00-1234567"} {
			if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
				held, err := partner.Payees{Keys: apitest.FieldKeys()}.HasTaxNumber(ctx, uuid.MustParse(id(p)), asked)
				if err == nil && !held {
					t.Errorf("the partner asked for %s: got not held, want held", asked)
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
	})
}

// TestTaxNumberMismatches: a number that does not match its scheme's
// pattern is refused at its field in plain words, or recorded with that
// warning where the scheme says so; an unknown and an inactive scheme are
// refused.
func TestTaxNumberMismatches(t *testing.T) {
	e := schemesEnv(t)
	const fallback = `^[A-Z]{2}\d+$`
	e.Must(201, "POST", schemesPath, `{"code": "FR_VAT", "country_code": "FR", "name": "VAT number", "pattern": "^[A-Z]{2}\\d+$"}`, "")
	e.Must(201, "POST", schemesPath, `{"code": "FR_X", "country_code": "FR", "name": "Office code", "pattern": "^\\d$"}`, "")
	for scheme, want := range map[string]string{
		"AE_VAT_TRN": "A VAT TRN is 15 digits, for example 123456789012345.",
		"AE_TIN":     "A TIN (e-invoicing) is 10 digits, for example 1234567890.",
		"AE_CT_TRN":  "A Corporate Tax TRN is 15 digits, for example 123456789012345.",
		"CA_GST_HST": "A GST/HST number is 9 digits, RT and 4 digits, for example 123456789RT0001.",
		"CA_PST_BC":  "A PST number (British Columbia) is PST and 8 digits, for example PST12345678.",
		"CA_BN":      "A Business Number is 9 digits, for example 123456789.",
		"FR_VAT":     "A VAT number matches " + fallback + ".",
		"FR_X":       "An Office code is 1 digit, for example 1.",
	} {
		t.Run(scheme, func(t *testing.T) {
			p := e.in(t).Problem(422, "partner.tax_number_mismatch", "POST", "/v1/business-partners", e.supplierWith("Wrong", "AE_EXCISE_TRN", "1", scheme, "12-X"), "")
			f := apitest.List(t, p, "errors")[0].(map[string]any)
			if f["field"] != "tax_identifiers[1].value" || f["message"] != want {
				t.Errorf("the refusal: got %v at %v, want %s at tax_identifiers[1].value", f["message"], f["field"], want)
			}
		})
	}
	for scheme, want := range map[string]string{
		"CA_QST":    "A QST number is 10 digits, TQ and 4 digits, or NR and 8 digits, or 9 digits, for example 1234567890TQ0001.",
		"CA_PST_SK": "A PST number (Saskatchewan) is 7 digits, for example 1234567.",
		"CA_RST_MB": "An RST number (Manitoba) is 7 digits, or 9 digits, MT and 4 digits, for example 1234567.",
	} {
		t.Run(scheme, func(t *testing.T) {
			p, c := e.in(t).create(t, e.supplierWith("Warned "+scheme, scheme, "12-X"+scheme))
			w := apitest.List(t, c, "warnings")
			if len(w) != 1 || w[0].(map[string]any)["code"] != "partner.tax_number_mismatch" || w[0].(map[string]any)["message"] != want {
				t.Errorf("warnings: got %v, want one partner.tax_number_mismatch saying %s", w, want)
			}
			if got := taxesOf(t, p); !strings.HasPrefix(got, scheme) {
				t.Errorf("tax numbers: got %s, want the %s recorded", got, scheme)
			}
		})
	}
	e.Problem(422, "partner.tax_number_mismatch", "POST", "/v1/business-partners", e.supplierWith("Empty", "AE_EXCISE_TRN", " - "), "")
	refused := e.Problem(422, "partner.unknown_tax_scheme", "POST", "/v1/business-partners", e.supplierWith("Unknown", "CA_TAX", "123456789"), "")
	if f := apitest.List(t, refused, "errors")[0].(map[string]any)["field"]; f != "tax_identifiers[0].scheme" {
		t.Errorf("the unknown scheme's field: got %v, want tax_identifiers[0].scheme", f)
	}
	bn, tag := e.scheme(t, "CA_BN")
	e.Must(200, "PATCH", schemesPath+"/"+id(bn), `{"is_active": false}`, tag)
	e.Problem(422, "partner.unknown_tax_scheme", "POST", "/v1/business-partners", e.supplierWith("Inactive", "CA_BN", "123456789"), "")
}

// TestNonResidentRegistrations: a GST/HST number ending RT9999 and a QST
// number starting NR are flagged on the partner and in the list, whichever
// way they were recorded, and payables are told of them; a number that only
// looks like one is not, nor one of a partner whose personal data is
// blocked.
func TestNonResidentRegistrations(t *testing.T) {
	e := privacyEnv(t)
	registration := func(p map[string]any) string {
		var scheme string
		if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) (err error) {
			scheme, err = partner.Payees{Keys: apitest.FieldKeys()}.NonResidentRegistration(ctx, uuid.MustParse(id(p)))
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return scheme
	}
	for name, c := range map[string]struct {
		taxes        []string
		want, scheme string
	}{
		"GST":     {[]string{"CA_GST_HST", "123456789RT9999"}, "CA_GST_HST:9999!", "CA_GST_HST"},
		"QST":     {[]string{"CA_GST_HST", "223456789RT0001", "CA_QST", "NR12345678"}, "CA_GST_HST:0001 CA_QST:5678!", "CA_QST"},
		"neither": {[]string{"CA_QST", "3234567890TQ0001", "CA_BN", "123459999"}, "CA_BN:9999 CA_QST:0001", ""},
		"digits":  {[]string{"CA_RST_MB", "1239999"}, "CA_RST_MB:9999", ""},
	} {
		t.Run(name, func(t *testing.T) {
			p, _ := e.in(t).create(t, e.supplierWith(name, c.taxes...))
			if got := taxesOf(t, p); got != c.want {
				t.Errorf("created: got %s, want %s", got, c.want)
			}
			page, _ := e.in(t).Must(200, "GET", "/v1/business-partners?number="+text(p["number"]), "", "")
			if got := taxesOf(t, apitest.List(t, page, "items")[0].(map[string]any)); got != c.want {
				t.Errorf("listed: got %s, want %s", got, c.want)
			}
			if got := registration(p); got != c.scheme {
				t.Errorf("as payables read it: got %q, want %q", got, c.scheme)
			}
		})
	}
	t.Run("recorded with a hyphen before the check", func(t *testing.T) {
		p := e.in(t).active(t, "Older", 0)
		pgtest.Exec(t, `DELETE FROM partner.tax_identifier WHERE partner_id = $1`, id(p))
		apitest.TaxIdentifier(t, e.ten.ID, uuid.MustParse(id(p)), e.ten.Human.ID, "CA_GST_HST", "123456789-RT-9999")
		got, _ := e.Must(200, "GET", "/v1/business-partners/"+id(p), "", "")
		if x := taxesOf(t, got); x != "CA_GST_HST:9999!" {
			t.Errorf("read: got %s, want it flagged", x)
		}
		e.blockPersonal(t, p)
		blocked, _ := e.Must(200, "GET", "/v1/business-partners/"+id(p), "", "")
		if x := taxesOf(t, blocked); strings.Contains(x, "!") {
			t.Errorf("its personal data blocked: got %s, want no flag", x)
		}
	})
}

// TestUnlistedTaxNumbers: the numbers under a scheme that is not in the
// list stay on their partner, which can still be changed, and are listed
// for review by the partner's number, masked when its personal data is
// blocked and gone from the list once it is deleted, or once the scheme is
// added.
func TestUnlistedTaxNumbers(t *testing.T) {
	e := privacyEnv(t)
	e.ten.Grant(t, "partner.tax_scheme.manage", e.ten.Human)
	in := e.migrated("Import GmbH", 0)
	in.TaxIdentifiers = []partner.TaxInput{{Scheme: "DE_TAX", Value: "12/345-1111"}, {Scheme: "DE_VAT", Value: "DE999992222"}, {Scheme: "CA_BN", Value: "123456789"}}
	first, err := e.migrate(t, in)
	if err != nil {
		t.Fatal(err)
	}
	second := e.active(t, "Typed Ltd", 0)
	apitest.TaxIdentifier(t, e.ten.ID, uuid.MustParse(id(second)), e.ten.Human.ID, "DE_TAX", "3333")
	list := func(query string) string {
		t.Helper()
		page, _ := e.Must(200, "GET", "/v1/unlisted-tax-numbers"+query, "", "")
		var out []string
		for _, it := range apitest.List(t, page, "items") {
			p := it.(map[string]any)
			out = append(out, text(p["partner_name"])+" "+text(p["partner_country_code"])+" "+taxesOf(t, p))
		}
		return strings.Join(out, "; ")
	}
	if got, want := list(""), "Import GmbH DE DE_TAX:1111 DE_VAT:2222; Typed Ltd DE DE_TAX:3333"; got != want {
		t.Errorf("unlisted: got %s, want %s", got, want)
	}
	if got, want := list("?scheme=DE_VAT"), "Import GmbH DE DE_VAT:2222"; got != want {
		t.Errorf("under DE_VAT: got %s, want %s", got, want)
	}
	if got, want := list("?page_size=1"), "Import GmbH DE DE_TAX:1111 DE_VAT:2222"; got != want {
		t.Errorf("the first page: got %s, want %s", got, want)
	}
	change, _ := e.Must(201, "POST", "/v1/partner-changes", e.update(first.String(), `{"name": "Import AG"}`), "")
	e.mustApply(t, id(change))
	changed, _ := e.Must(200, "GET", "/v1/business-partners/"+first.String(), "", "")
	if got := taxesOf(t, changed); got != "CA_BN:6789 DE_TAX:1111 DE_VAT:2222" {
		t.Errorf("changed otherwise: got %s, want its numbers as they were", got)
	}
	e.Must(201, "POST", schemesPath, `{"code": "DE_VAT", "country_code": "DE", "name": "VAT identification number"}`, "")
	if got, want := list(""), "Import AG DE DE_TAX:1111; Typed Ltd DE DE_TAX:3333"; got != want {
		t.Errorf("the scheme added: got %s, want %s", got, want)
	}
	e.blockPersonal(t, second)
	if got, want := list(""), "Import AG DE DE_TAX:1111; [blocked] DE DE_TAX:XXXX"; got != want {
		t.Errorf("personal data blocked: got %s, want %s", got, want)
	}
	pgtest.Unguarded(t, `UPDATE partner.business_partner SET personal_data_deleted_at = now() WHERE id = $1`, id(second))
	if got, want := list(""), "Import AG DE DE_TAX:1111"; got != want {
		t.Errorf("personal data deleted: got %s, want %s", got, want)
	}
	t.Run("a listed scheme is checked in a migration run too", func(t *testing.T) {
		in := e.migrated("Wrong GmbH", 0)
		in.TaxIdentifiers = []partner.TaxInput{{Scheme: "CA_BN", Value: "12"}}
		if _, err := e.migrate(t, in); problem.From(err).Code != "partner.tax_number_mismatch" {
			t.Errorf("a Business Number of two digits: got %v, want partner.tax_number_mismatch", err)
		}
	})
}

// TestTaxSchemeFailures calls the scheme operations and what other
// contexts read outside a unit of work and with each of their statements
// failing in turn.
func TestTaxSchemeFailures(t *testing.T) {
	e := schemesEnv(t)
	bn, _ := e.scheme(t, "CA_BN")
	p, _ := e.create(t, e.supplierWith("Failing", "CA_QST", "NR12345678"))
	apitest.TaxIdentifier(t, e.ten.ID, uuid.MustParse(id(p)), e.ten.Human.ID, "DE_TAX", "1")
	pgtest.Exec(t, `UPDATE partner.business_partner SET status = 'blocked', personal_data_blocked_at = now(), version = version + 1 WHERE id = $1`,
		id(e.active(t, "Blocked", 0)))
	pgtest.Exec(t, `INSERT INTO partner.tax_identifier (tenant_id, partner_id, scheme, value_cipher, value_fingerprint, value_last4, created_by, updated_by)
		SELECT tenant_id, id, 'DE_TAX', '\x00', repeat('d', 64), '1', created_by, created_by FROM partner.business_partner WHERE tenant_id = $1 AND name = 'Blocked'`, e.ten.ID)
	h := endpoints()
	scheme := uuid.MustParse(id(bn))
	calls := map[string]func(ctx context.Context) error{
		"list": func(ctx context.Context) error {
			_, err := h.ListTaxNumberSchemes(ctx, gen.ListTaxNumberSchemesParams{})
			return err
		},
		"get": func(ctx context.Context) error {
			_, err := h.GetTaxNumberScheme(ctx, gen.GetTaxNumberSchemeParams{ID: scheme})
			return err
		},
		"create": func(ctx context.Context) error {
			_, err := h.CreateTaxNumberScheme(ctx, &gen.TaxNumberSchemeCreate{Code: "FR_VAT", CountryCode: "FR", Name: "VAT"}, gen.CreateTaxNumberSchemeParams{})
			return err
		},
		"update": func(ctx context.Context) error {
			_, err := h.UpdateTaxNumberScheme(ctx, &gen.TaxNumberSchemeUpdate{Name: gen.NewOptString("BN")}, gen.UpdateTaxNumberSchemeParams{ID: scheme, IfMatch: "*"})
			return err
		},
		"unlisted": func(ctx context.Context) error {
			_, err := h.ListUnlistedTaxNumbers(ctx, gen.ListUnlistedTaxNumbersParams{})
			return err
		},
		"get a non-resident": func(ctx context.Context) error {
			_, err := h.GetBusinessPartner(ctx, gen.GetBusinessPartnerParams{ID: uuid.MustParse(id(p))})
			return err
		},
		"list non-residents": func(ctx context.Context) error {
			_, err := h.ListBusinessPartners(ctx, gen.ListBusinessPartnersParams{})
			return err
		},
		"non-resident registration": func(ctx context.Context) error {
			_, err := partner.Payees{Keys: apitest.FieldKeys()}.NonResidentRegistration(ctx, uuid.MustParse(id(p)))
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(context.Background()); err == nil {
				t.Error("outside a unit of work: got no error, want one")
			}
			apitest.EveryFailure(t, e.ten, e.ten.Human, name, call)
		})
	}
	t.Run("a page size of none", func(t *testing.T) {
		zero := gen.NewOptInt32(0)
		for name, call := range map[string]func(ctx context.Context) error{
			"schemes": func(ctx context.Context) error {
				_, err := h.ListTaxNumberSchemes(ctx, gen.ListTaxNumberSchemesParams{PageSize: zero})
				return err
			},
			"unlisted": func(ctx context.Context) error {
				_, err := h.ListUnlistedTaxNumbers(ctx, gen.ListUnlistedTaxNumbersParams{PageSize: zero})
				return err
			},
		} {
			if err := apitest.InRequest(t, e.ten, e.ten.Human, call); err == nil {
				t.Errorf("%s: got no error, want page_size 0 refused", name)
			}
		}
	})
	t.Run("a number that does not open", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE partner.tax_identifier SET value_cipher = '\x00', version = version + 1 WHERE partner_id = $1 AND scheme = 'CA_QST'`, id(p))
		if err := apitest.InRequest(t, e.ten, e.ten.Human, calls["get a non-resident"]); err == nil {
			t.Error("got no error, want the failure to open it")
		}
	})
	t.Run("a stored pattern that does not compile", func(t *testing.T) {
		pgtest.Exec(t, `UPDATE partner.tax_number_scheme SET pattern = '(', version = version + 1 WHERE id = $1`, scheme)
		e.in(t).Problem(500, "platform.internal", "POST", "/v1/business-partners", e.supplierWith("Pattern", "CA_BN", "123456789"), "")
	})
	t.Run("the seed", func(t *testing.T) {
		if err := apitest.InRequest(t, e.ten, e.ten.Human, func(ctx context.Context) error {
			tx, _, err := reqctx.Request(ctx)
			if err != nil {
				return err
			}
			return partner.SeedTaxNumberSchemes(ctx, tx, e.ten.ID, e.ten.Human.ID)
		}); err == nil || !strings.Contains(err.Error(), "seed the tax number schemes") {
			t.Errorf("a tenant that has them: got %v, want the seed refused", err)
		}
	})
}
