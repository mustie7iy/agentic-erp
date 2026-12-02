package collections_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/internal/app/apitest"
	"github.com/mustie7iy/agentic-erp/internal/platform/pgtest"
)

// assignmentOf is the JSON of an assignment of the customer of the
// company to the collector.
func assignmentOf(company, customer, collector uuid.UUID) string {
	return fmt.Sprintf(`{"legal_entity_id": %q, "customer_id": %q, "collector_id": %q}`, company, customer, collector)
}

// assign assigns a customer and returns the assignment's id and entity tag.
func (e env) assign(t *testing.T, customer, collector uuid.UUID) (id, tag string) {
	t.Helper()
	got, tag := e.Must(201, "POST", "/v1/collector-assignments", assignmentOf(e.DE, customer, collector), "")
	return apitest.String(t, got, "id"), tag
}

// caller is who reads the worklist: the tests' person or another.
type caller interface {
	Must(code int, method, path, body, ifMatch string) (map[string]any, string)
}

// collectorsListed are the worklist of company 2000 at the key date, read
// by the caller with the query, and its customers as "number
// collector_name collector_active".
func (e env) collectorsListed(t *testing.T, c caller, query string) (string, map[string]any) {
	t.Helper()
	got, _ := c.Must(200, "GET", "/v1/collection-worklist?legal_entity_id="+e.DE.String()+"&key_date="+keyDate+query, "", "")
	var rows []string
	for _, c := range objects(t, got, "items") {
		rows = append(rows, fmt.Sprintf("%v %v %v", c["customer_number"], c["collector_name"], c["collector_active"]))
	}
	return strings.Join(rows, ", "), got
}

// TestCollectorAssignments (T76j acceptance): Northwind is assigned to
// Ruth and Southwind to Alex; each reads their own customers on the
// worklist with collector=me, a lead reads either's by id, and the
// unfiltered worklist shows every customer with its collector; a customer
// has one collector at a time. Southwind's assignment removed, it is
// listed under no collector; Ruth deactivated, Northwind stays hers,
// flagged. Each change is audited with the collector's id and no name.
func TestCollectorAssignments(t *testing.T) {
	e := setup(t)
	e.story(t)
	ruth, alex := e.Person(t, "Ruth Receivables"), e.Person(t, "Alex Payables")
	north, _ := e.assign(t, e.north, ruth.ID)
	south, southTag := e.assign(t, e.south, alex.ID)
	got, _ := e.Must(200, "GET", "/v1/collector-assignments/"+north, "", "")
	want := "status active, customer_number BP70000002, customer_name Northwind Traders, company_code 2000, collector_id " + ruth.ID.String() +
		", collector_name Ruth Receivables, collector_active true, version 1"
	if g := fields(t, got, "status", "customer_number", "customer_name", "company_code", "collector_id", "collector_name", "collector_active",
		"version"); g != want {
		t.Errorf("Northwind's assignment: got %s, want %s", g, want)
	}
	e.Problem(409, "collections.customer_assigned", "POST", "/v1/collector-assignments", assignmentOf(e.DE, e.north, alex.ID), "")

	for _, c := range []struct{ name, query, want string }{
		{"every customer", "", "BP70000002 Ruth Receivables true, BP70000001 Alex Payables true"},
		{"Ruth's by id", "&collector=" + ruth.ID.String(), "BP70000002 Ruth Receivables true"},
		{"Alex's by id", "&collector=" + alex.ID.String(), "BP70000001 Alex Payables true"},
		{"a collector of nobody", "&collector=" + uuid.NewString(), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			if g, _ := e.collectorsListed(t, e.In(t), c.query); g != c.want {
				t.Errorf("got %q, want %q", g, c.want)
			}
		})
	}
	for _, c := range []struct {
		name, want, overdue string
		as                  pgtest.Actor
	}{
		{"Ruth's own", "BP70000002 Ruth Receivables true", "220.00", ruth},
		{"Alex's own", "BP70000001 Alex Payables true", "160.00", alex},
		{"the lead's own, none", "", "0.00", e.Tenant.Human},
	} {
		t.Run(c.name, func(t *testing.T) {
			g, page := e.collectorsListed(t, e.In(t).As(c.as), "&collector=me")
			if g != c.want {
				t.Errorf("got %q, want %q", g, c.want)
			}
			if total := fields(t, page, "customer_count", "overdue_amount"); !strings.Contains(total, c.overdue+" EUR") {
				t.Errorf("totals: got %s, want only the collector's customers, %s EUR overdue", total, c.overdue)
			}
		})
	}

	removed, removedTag := e.Must(200, "POST", "/v1/collector-assignments/"+south+":remove", "", southTag)
	if g, w := fields(t, removed, "status", "removed_by", "removed_by_name", "version"),
		"status removed, removed_by "+e.Tenant.Human.ID.String()+", removed_by_name human, version 2"; g != w {
		t.Errorf("removed: got %s, want %s", g, w)
	}
	e.Problem(409, "collections.assignment_removed", "POST", "/v1/collector-assignments/"+south+":remove", "", removedTag)
	e.Problem(412, "request.version_mismatch", "POST", "/v1/collector-assignments/"+north+":remove", "", `"7"`)
	if g, _ := e.collectorsListed(t, e, ""); g != "BP70000002 Ruth Receivables true, BP70000001 <nil> <nil>" {
		t.Errorf("after the removal: got %q, want Southwind under no collector", g)
	}
	if g, _ := e.collectorsListed(t, e, "&collector="+alex.ID.String()); g != "" {
		t.Errorf("Alex's after the removal: got %q, want none", g)
	}

	pgtest.Exec(t, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, ruth.ID)
	if g, _ := e.collectorsListed(t, e, ""); g != "BP70000002 Ruth Receivables false, BP70000001 <nil> <nil>" {
		t.Errorf("Ruth deactivated: got %q, want Northwind still hers, flagged", g)
	}
	if got, _ := e.Must(200, "GET", "/v1/collector-assignments/"+north, "", ""); got["collector_active"] != false || got["status"] != "active" {
		t.Errorf("Ruth deactivated: got collector_active %v, status %v, want false and active", got["collector_active"], got["status"])
	}
	e.Problem(422, "collections.collector_invalid", "POST", "/v1/collector-assignments", assignmentOf(e.DE, e.south, ruth.ID), "")

	var audits int
	var named bool
	pgtest.Scan(t, `SELECT count(*), bool_or(detail::text LIKE '%Receivables%' OR detail::text LIKE '%Payables%') FROM audit.audit_event
		WHERE tenant_id = $1 AND action LIKE 'collections.collector_assignment.%' AND detail->>'collector_id' IS NOT NULL`, []any{e.Tenant.ID}, &audits, &named)
	if audits != 3 || named {
		t.Errorf("audit records: got %d, a name in one %v; want 3, two made and one removed, by collector id alone", audits, named)
	}
}

// TestCollectorAssignmentLists: the assignments are listed the latest
// first, page by page, filtered by company, customer, collector (me or an
// id) and status.
func TestCollectorAssignmentLists(t *testing.T) {
	e := setup(t)
	ruth := e.Person(t, "Ruth Receivables")
	first, tag := e.assign(t, e.north, ruth.ID)
	second, _ := e.assign(t, e.south, e.Tenant.Human.ID)
	e.Must(200, "POST", "/v1/collector-assignments/"+first+":remove", "", tag)
	// Eastwind in company 1000 too: a page of two companies judges each one's collectors.
	other, _ := e.Must(201, "POST", "/v1/collector-assignments", assignmentOf(e.US, e.east, e.Tenant.Human.ID), "")
	third := apitest.String(t, other, "id")
	page, _ := e.Must(200, "GET", "/v1/collector-assignments?page_size=1&legal_entity_id="+e.DE.String(), "", "")
	next := apitest.String(t, page, "next_page_token")
	rest, _ := e.Must(200, "GET", "/v1/collector-assignments?page_size=1&legal_entity_id="+e.DE.String()+"&page_token="+next, "", "")
	if a, b := apitest.String(t, objects(t, page, "items")[0], "id"), apitest.String(t, objects(t, rest, "items")[0], "id"); a != second || b != first {
		t.Errorf("pages of one: got %s then %s, want %s then %s", a, b, second, first)
	}
	for _, c := range []struct{ name, query, want string }{
		{"all", "", third + " " + second + " " + first},
		{"the company's", "?legal_entity_id=" + e.DE.String(), second + " " + first},
		{"another company's", "?legal_entity_id=" + uuid.NewString(), ""},
		{"Northwind's", "?customer_id=" + e.north.String(), first},
		{"mine", "?collector=me", third + " " + second},
		{"Ruth's", "?collector=" + ruth.ID.String(), first},
		{"active", "?status=active", third + " " + second},
		{"removed", "?status=removed", first},
	} {
		t.Run(c.name, func(t *testing.T) {
			page, _ := e.In(t).Must(200, "GET", "/v1/collector-assignments"+c.query, "", "")
			var ids []string
			for _, a := range objects(t, page, "items") {
				ids = append(ids, apitest.String(t, a, "id"))
				if a["collector_active"] != true {
					t.Errorf("%v's collector_active: got %v, want true in its own company", a["company_code"], a["collector_active"])
				}
			}
			if g := strings.Join(ids, " "); g != c.want {
				t.Errorf("got %s, want %s", g, c.want)
			}
		})
	}
}

// TestCollectorRefusals: an agent, a service, an unknown or blocked
// principal, a person without the company's access and a person without
// the collector's permission are refused as the collector, each with the
// rule it broke; a customer that is no business partner and a company the
// caller may not act in are refused naming their fields; an unknown
// assignment is not found.
func TestCollectorRefusals(t *testing.T) {
	e := setup(t)
	blocked := e.Person(t, "Blocked Person")
	pgtest.Exec(t, `UPDATE identity.principal SET status = 'blocked', version = version + 1 WHERE tenant_id = $1 AND id = $2`, e.Tenant.ID, blocked.ID)
	elsewhere := e.Reader(t, "A colleague of company 1000", e.US)
	noRole := uuid.Must(uuid.NewV7())
	pgtest.Exec(t, `INSERT INTO identity.principal (tenant_id, id, kind, external_issuer, external_subject, display_name, all_companies, status, created_by,
		updated_by) VALUES ($1, $2, 'human', $3, $4, 'No role', true, 'active', $2, $2)`, e.Tenant.ID, noRole, pgtest.Issuer(t), "human|"+noRole.String())
	for _, c := range []struct {
		name    string
		body    string
		code    string
		field   string
		message string
		status  int
	}{
		{"an agent", assignmentOf(e.DE, e.north, e.Tenant.Agent.ID), "collections.collector_invalid", "collector_id", "an active person of the tenant", 422},
		{"a service", assignmentOf(e.DE, e.north, e.Tenant.Service.ID), "collections.collector_invalid", "collector_id", "an active person of the tenant", 422},
		{"an unknown principal", assignmentOf(e.DE, e.north, uuid.New()), "collections.collector_invalid", "collector_id", "an active person of the tenant", 422},
		{"a blocked person", assignmentOf(e.DE, e.north, blocked.ID), "collections.collector_invalid", "collector_id", "an active person of the tenant", 422},
		{"a person of another company", assignmentOf(e.DE, e.north, elsewhere.ID), "collections.collector_invalid", "collector_id",
			"a person with access to company 2000", 422},
		{"a person without the permission", assignmentOf(e.DE, e.north, noRole), "collections.collector_invalid", "collector_id",
			"a person who may use collections.worklist.write", 422},
		{"a customer that is no business partner", assignmentOf(e.DE, uuid.New(), e.Tenant.Human.ID), "request.reference_not_found", "customer_id", "", 422},
		{"a company the caller may not act in", assignmentOf(uuid.New(), e.north, e.Tenant.Human.ID), "request.reference_not_found", "legal_entity_id", "", 422},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := e.In(t).Problem(c.status, c.code, "POST", "/v1/collector-assignments", c.body, "")
			errs := mustJSON(t, p["errors"])
			if !strings.Contains(errs, `"field":"`+c.field+`"`) || !strings.Contains(errs, c.message) {
				t.Errorf("errors: got %v, want one naming %s: %s", errs, c.field, c.message)
			}
		})
	}
	e.Problem(404, "request.not_found", "GET", "/v1/collector-assignments/"+uuid.NewString(), "", "")
	e.Problem(404, "request.not_found", "POST", "/v1/collector-assignments/"+uuid.NewString()+":remove", "", `"1"`)
}
