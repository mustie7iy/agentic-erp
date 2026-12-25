package db

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// contactPerson inserts a contact person of the partner with the columns
// of set changed (migration 000656; ADR-0063 As built V231).
func contactPerson(f fixture, partner uuid.UUID, set map[string]any) stmt {
	row := map[string]any{"tenant_id": f.tenant, "name": "Dana Ortiz", "function": "Head of purchasing", "department": "Purchasing",
		"email": "dana@example.com", "phone": "+971 4 555 0142", "status": "active", "version": 1}
	for k, v := range set {
		row[k] = v
	}
	return step(`INSERT INTO partner.contact_person (tenant_id, id, partner_id, name, function, department, email, phone, status, version, created_by,
			updated_by) VALUES ($1, gen_random_uuid(), $2, $3, $4, $5, $6, $7, $8, $9, $10, $10)`,
		row["tenant_id"], partner, row["name"], row["function"], row["department"], row["email"], row["phone"], row["status"], row["version"], f.actor)
}

// asCustomer gives the fixture's supplier the customer role too.
func asCustomer(f fixture) stmt {
	return step(`INSERT INTO partner.partner_role (tenant_id, partner_id, role, created_by) VALUES ($1, $2, 'customer', $3)`, f.tenant, f.supplier, f.actor)
}

// deleted marks the customer's personal data blocked and deleted, as a
// deletion run does before it blanks its rows.
var deleted = step(`UPDATE partner.business_partner SET status = 'blocked', personal_data_blocked_at = now(), personal_data_deleted_at = now(),
	version = version + 1 WHERE id IN (SELECT partner_id FROM partner.partner_role WHERE role = 'customer')`)

// TestContactPersonRules: every rule the database enforces on a
// customer's contact person (V231, 000656): a partner with the customer
// role; a name of 1 to 200 characters, a function and a department of 1
// to 100, an e-mail address of 1 to 320, a telephone number of 1 to 40;
// status active or inactive; the version from 1; its customer and role
// never change, and it is never deleted; once its partner's personal
// data is deleted none is added and one changes only to its blanked
// form; and a tenant's rows are its own.
func TestContactPersonRules(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name   string
		set    map[string]any
		before []stmt // run before the insert
		then   []stmt // run after it
		want   string // empty: allowed
	}{
		{"a contact person", nil, nil, nil, ""},
		{"only a name", map[string]any{"function": nil, "department": nil, "email": nil, "phone": nil}, nil, nil, ""},
		{"set inactive and changed", nil, nil, []stmt{step(`UPDATE partner.contact_person SET status = 'inactive', name = 'D. Ortiz', email = NULL,
			version = version + 1`)}, ""},
		{"blanked once deleted", nil, nil, []stmt{deleted, step(`UPDATE partner.contact_person SET name = '[deleted]', function = '[deleted]',
			department = '[deleted]', email = '[deleted]', phone = '[deleted]', version = version + 1`)}, ""},
		{"an empty name", map[string]any{"name": ""}, nil, nil, "contact_person_name_check"},
		{"a name over 200 characters", map[string]any{"name": strings.Repeat("a", 201)}, nil, nil, "contact_person_name_check"},
		{"an empty function", map[string]any{"function": ""}, nil, nil, "contact_person_function_check"},
		{"a function over 100 characters", map[string]any{"function": strings.Repeat("a", 101)}, nil, nil, "contact_person_function_check"},
		{"an empty department", map[string]any{"department": ""}, nil, nil, "contact_person_department_check"},
		{"a department over 100 characters", map[string]any{"department": strings.Repeat("a", 101)}, nil, nil, "contact_person_department_check"},
		{"an empty e-mail address", map[string]any{"email": ""}, nil, nil, "contact_person_email_check"},
		{"an e-mail address over 320 characters", map[string]any{"email": strings.Repeat("a", 321)}, nil, nil, "contact_person_email_check"},
		{"an empty telephone number", map[string]any{"phone": ""}, nil, nil, "contact_person_phone_check"},
		{"a telephone number over 40 characters", map[string]any{"phone": strings.Repeat("1", 41)}, nil, nil, "contact_person_phone_check"},
		{"an unknown status", map[string]any{"status": "gone"}, nil, nil, "contact_person_status_check"},
		{"version 0", map[string]any{"version": 0}, nil, nil, "contact_person_version_check"},
		{"moved to another partner", nil, nil, []stmt{step(`UPDATE partner.contact_person SET partner_id = gen_random_uuid(), version = version + 1`)}, "permission denied"},
		{"deleted", nil, nil, []stmt{step(`DELETE FROM partner.contact_person`)}, "permission denied"},
		{"added once deleted", nil, []stmt{deleted}, nil, "contact_person_personal_data_deleted"},
		{"changed once deleted", nil, nil, []stmt{deleted, step(`UPDATE partner.contact_person SET name = 'Someone else', version = version + 1`)},
			"contact_person_personal_data_deleted"},
		{"an empty field filled when blanked", map[string]any{"phone": nil}, nil, []stmt{deleted, step(`UPDATE partner.contact_person
			SET name = '[deleted]', function = '[deleted]', department = '[deleted]', email = '[deleted]', phone = '[deleted]', version = version + 1`)},
			"contact_person_personal_data_deleted"},
		{"the status changed when blanked", nil, nil, []stmt{deleted, step(`UPDATE partner.contact_person SET name = '[deleted]',
			function = '[deleted]', department = '[deleted]', email = '[deleted]', phone = '[deleted]', status = 'inactive', version = version + 1`)},
			"contact_person_personal_data_deleted"},
		{"another tenant's row", map[string]any{"tenant_id": id()}, nil, nil, "row-level security"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			err := asApp(t, f.tenant, func(tx pgx.Tx) error {
				steps := append(append([]stmt{asCustomer(f)}, c.before...), contactPerson(f, f.supplier, c.set))
				return all(tx, append(steps, c.then...)...)
			})
			if c.want == "" {
				if err != nil {
					t.Fatalf("got %v, want it allowed", err)
				}
				return
			}
			failsWith(t, err, c.want)
		})
	}
	t.Run("a partner without the customer role", func(t *testing.T) {
		f := newFixture(t)
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error { return all(tx, contactPerson(f, f.supplier, nil)) }), "contact_person_customer")
	})
	t.Run("another role named", func(t *testing.T) {
		f := newFixture(t)
		failsWith(t, asApp(t, f.tenant, func(tx pgx.Tx) error {
			return all(tx, asCustomer(f), step(`INSERT INTO partner.contact_person (tenant_id, id, partner_id, role_customer, name, created_by, updated_by)
				VALUES ($1, gen_random_uuid(), $2, 'supplier', 'Dana', $3, $3)`, f.tenant, f.supplier, f.actor))
		}), "contact_person_role_customer_check")
	})
}

// TestContactPersonDownRefused (000656): the down refuses, rather than
// drops, a customer's contact person, which the previous version cannot
// hold (06 §6.4).
func TestContactPersonDownRefused(t *testing.T) {
	need(t)
	f := newFixture(t)
	downRefused(t, migrationNamed(t, "000656_partner_contact_person").Down, f.tenant, []stmt{asCustomer(f), contactPerson(f, f.supplier, nil)},
		"customers' contact persons exist")
}
