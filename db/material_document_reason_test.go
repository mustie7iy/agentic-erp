package db

import (
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// reasonDocument is a document of the scene's company naming the reason
// of its own.
func (s inventoryScene) reasonDocument(doc uuid.UUID, number, movementType string, reversalOf *uuid.UUID, reason string) stmt {
	return step(`INSERT INTO inventory.material_document (tenant_id, id, legal_entity_id, fiscal_year, number, movement_type, posting_date,
			reversal_of_id, reason_code, created_by) VALUES ($1, $2, $3, 2026, $4, $5, '2026-11-20', $6, $7, $1)`,
		s.tenant, doc, s.company, number, movementType, reversalOf, reason)
}

// TestMaterialDocumentReasonRules (S1c5, migration 000534; ADR-0082 As
// built S1c5): a document names no reason of its own, or, a reversal
// only, a code of 1 to 10 capitals, digits or underscores, as the
// configuration's reasons are.
func TestMaterialDocumentReasonRules(t *testing.T) {
	need(t)
	for _, c := range []struct {
		name, reason string
		reversal     bool
		want         string // empty: allowed
	}{
		{"a reversal's reason", "0010", true, ""},
		{"a reversal's reason of ten", "FOUND_OK01", true, ""},
		{"a reason of eleven", "FOUND_OK001", true, "material_document_reason_code_check"},
		{"a reason in small letters", "found", true, "material_document_reason_code_check"},
		{"an empty reason", "", true, "material_document_reason_code_check"},
		{"a reason on a document that reverses none", "0010", false, "material_document_reason_reversal"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
			stmts := []stmt{s.reasonDocument(s.doc, "MD1", "561", nil, c.reason)}
			if c.reversal {
				stmts = []stmt{s.document(s.doc, "MD1", "561", nil), s.reasonDocument(id(), "MD2", "562", &s.doc, c.reason)}
			}
			err := asApp(t, s.tenant, func(tx pgx.Tx) error { return all(tx, stmts...) })
			if c.want != "" {
				failsWith(t, err, c.want)
				return
			}
			if err != nil {
				t.Fatalf("got %v, want no error", err)
			}
		})
	}
	t.Run("a reversal without one", func(t *testing.T) {
		s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
		if err := asApp(t, s.tenant, func(tx pgx.Tx) error {
			return all(tx, s.document(s.doc, "MD1", "561", nil), s.document(id(), "MD2", "562", &s.doc))
		}); err != nil {
			t.Fatalf("got %v, want no error", err)
		}
	})
}

// TestMaterialDocumentReasonDownRefused: 000534's down migration refuses
// to drop the reasons reversals name (06 §6.4: a down migration loses no
// data), reading every tenant's rows.
func TestMaterialDocumentReasonDownRefused(t *testing.T) {
	need(t)
	s := inventoryScene{tenant: id(), company: id(), doc: id(), stock: id(), material: id(), plant: id(), location: id()}
	downRefused(t, migrationNamed(t, "000534_material_document_reason").Down, s.tenant,
		[]stmt{s.document(s.doc, "MD1", "561", nil), s.reasonDocument(id(), "MD2", "562", &s.doc, "0010")},
		"reversals naming a reason of their own exist")
}
