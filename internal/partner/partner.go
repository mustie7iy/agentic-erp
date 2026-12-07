// Package partner is the business partner context (03-data-model §3.6):
// suppliers and customers on the SAP business partner model, with company
// data per role and legal entity, effective-dated addresses and bank
// accounts, and encrypted tax identifiers (ADR-0018). Master data changes
// are governed (SAP MDG): creating a partner, changing its data or bank
// details and unblocking it open a partner change that is applied only
// when its approval request is approved: the approvals context reports
// each request's outcome to Approvals, which applies, rejects or cancels
// the change. Blocking needs no approval and applies at once. Partner
// numbers and ids follow ADR-0004; personal data is blocked and blanked as
// ADR-0079 §11 and §12 set out.
package partner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/mustie7iy/agentic-erp/internal/platform/authz"
	"github.com/mustie7iy/agentic-erp/internal/platform/errs"
	"github.com/mustie7iy/agentic-erp/internal/platform/extensions"
	"github.com/mustie7iy/agentic-erp/internal/platform/fieldcrypt"
	"github.com/mustie7iy/agentic-erp/internal/platform/numbering"
	"github.com/mustie7iy/agentic-erp/internal/platform/outbox"
	"github.com/mustie7iy/agentic-erp/internal/platform/pagination"
	"github.com/mustie7iy/agentic-erp/internal/platform/problem"
	"github.com/mustie7iy/agentic-erp/internal/platform/reqctx"
	"github.com/mustie7iy/agentic-erp/internal/platform/rules"
	"github.com/mustie7iy/agentic-erp/internal/tenancy"
)

// Partner statuses.
const (
	Pending  = "pending"
	Active   = "active"
	Blocked  = "blocked"
	Inactive = "inactive"
)

// ReadPermission is the permission reading business partners requires
// (listBusinessPartners), and so another context's copy of one: an
// expansion never crosses permissions (04 §4.4).
const ReadPermission = "partner.supplier.read"

// Partner change kinds and statuses.
const (
	KindCreate     = "create"
	KindUpdate     = "update"
	KindBankChange = "bank_change"
	KindBlock      = "block"
	KindUnblock    = "unblock"

	ChangePending   = "pending"
	ChangeApplied   = "applied"
	ChangeRejected  = "rejected"
	ChangeCancelled = "cancelled"
)

func init() {
	fieldcrypt.Register(fieldcrypt.Column{Table: "partner.bank_account", Keys: []string{"id"}, Cipher: "account_cipher", Fingerprint: "account_fingerprint"})
	fieldcrypt.Register(fieldcrypt.Column{Table: "partner.tax_identifier", Keys: []string{"partner_id", "scheme"}, Cipher: "value_cipher", Fingerprint: "value_fingerprint", Versioned: true})
	fieldcrypt.Register(fieldcrypt.Column{Table: "partner.legal_registration", Keys: []string{"partner_id"}, Cipher: "identifier_cipher", Versioned: true})
	problem.RegisterConstraint("partner_change_one_pending", func() *problem.Problem {
		return problem.Conflict("partner.change_pending", "The partner already has a pending change of this kind; it must be decided first.")
	})
	problem.RegisterConstraint("address_tenant_id_partner_id_purpose_daterange_excl", func() *problem.Problem {
		return problem.Conflict("partner.address_overlap", "Another address of this purpose is valid in the same period.")
	})
	problem.RegisterConstraint("bank_account_tenant_id_partner_id_purpose_daterange_excl", func() *problem.Problem {
		return problem.Conflict("partner.bank_account_overlap", "Another bank account of this purpose is valid in the same period.")
	})
}

// LegalEntities is what the partner context reads about legal entities.
type LegalEntities interface {
	Entity(ctx context.Context, id uuid.UUID) (tenancy.Entity, bool, error)
}

// Accounts is what the partner context asks the ledger about accounts.
type Accounts interface {
	// IsReconciliationAccount reports whether the account reconciles the
	// subledger of the kind (supplier or customer) and can be posted in the
	// legal entity.
	IsReconciliationAccount(ctx context.Context, legalEntity, account uuid.UUID, kind string) (bool, error)
	// AccountNumbers returns the accounts' numbers by id, leaving out an
	// id of no account: a customer's company data is read with its
	// reconciliation account's number (T74a).
	AccountNumbers(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
	// IsWithholdingTaxCode reports whether the code is an active
	// withholding tax code of the legal entity (T46e).
	IsWithholdingTaxCode(ctx context.Context, legalEntity uuid.UUID, code string) (bool, error)
}

// PaymentMethods is what the partner context asks the payments context
// about payment methods (ADR-0038).
type PaymentMethods interface {
	// IsPaymentMethod reports whether the code is an active payment method
	// of the legal entity.
	IsPaymentMethod(ctx context.Context, legalEntity uuid.UUID, code string) (bool, error)
}

// PlanningGroups is what the partner context asks the cash context about
// planning groups (ADR-0051 §4); the composition root wires it, so the
// partner context does not depend on the cash context's package.
type PlanningGroups interface {
	// IsPlanningGroup reports whether the code is an active planning group
	// of the tenant.
	IsPlanningGroup(ctx context.Context, code string) (bool, error)
}

// Endpoints implements the partner part of the generated API.
type Endpoints struct {
	Pages          *pagination.Codec
	LegalEntities  LegalEntities
	Accounts       Accounts
	PaymentMethods PaymentMethods
	PlanningGroups PlanningGroups
	Keys           *fieldcrypt.Keyring
	Approvals      Opener
	Schemas        Settings     // the tenant's custom field schemas and companies' time zones (configuration context)
	Rules          rules.Source // the tenant's validation rules (configuration context)
	OpenItems      OpenItems    // the partner's open items (ledger context), asked before its personal data is blocked
	// Now is the clock partner's day is read at (partnerDay): nil is the
	// transaction's start; tests fix an instant.
	Now func() time.Time
}

// Ports are the other contexts and keys requests are checked and sealed with.
type Ports struct {
	LegalEntities  LegalEntities
	Accounts       Accounts
	PaymentMethods PaymentMethods
	PlanningGroups PlanningGroups
	Keys           *fieldcrypt.Keyring
	Schemas        Settings
	Rules          rules.Source
	Now            func() time.Time // as Endpoints.Now
}

func (e *Endpoints) ports() Ports {
	return Ports{LegalEntities: e.LegalEntities, Accounts: e.Accounts, PaymentMethods: e.PaymentMethods, PlanningGroups: e.PlanningGroups, Keys: e.Keys,
		Schemas: e.Schemas, Rules: e.Rules, Now: e.Now}
}

// day is partner's day now (partnerDay).
func (p Ports) day(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	return partnerDay(ctx, tx, p.Schemas, p.Now)
}

// checkRules evaluates the tenant's validation rules on a business partner
// as a write leaves it (ADR-0046); the write's audit names the object.
func (p Ports) checkRules(ctx context.Context, action, objectType string, id uuid.UUID, bp Partner) error {
	return rules.Writes{Entity: "business_partner", Source: p.Rules}.Check(ctx,
		rules.Write{Action: action, ObjectType: objectType, ID: id, Row: ruleRow(bp), Extensions: bp.Extensions})
}

// ruleRow is a business partner's header as its rules read it.
func ruleRow(bp Partner) map[string]any {
	return map[string]any{"kind": bp.Kind, "name": bp.Name, "legal_name": rules.Text(bp.LegalName), "country_code": bp.CountryCode,
		"language": rules.Text(bp.Language), "roles": bp.Roles}
}

// RuleSamples reads the recent business partners on which a simulation
// replays proposed rules (rules.Sampler, ADR-0046): those changed since
// the time given, newest first.
type RuleSamples struct{}

// Sample implements rules.Sampler.
func (RuleSamples) Sample(ctx context.Context, since time.Time, limit int) ([]rules.Sample, error) {
	tx, _, err := reqctx.Request(ctx)
	if err != nil {
		return nil, err
	}
	rows, _ := tx.Query(ctx, partnerSelect+` WHERE p.updated_at >= $1 ORDER BY p.updated_at DESC, p.id LIMIT $2`, since, limit)
	ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Partner, error) { return scanPartner(r) })
	if err != nil {
		return nil, fmt.Errorf("partner: sample business partners for rules: %w", err)
	}
	out := make([]rules.Sample, len(ps))
	for i, bp := range ps { // a partner of any status can be changed: none is historical
		out[i] = rules.Sample{ID: bp.ID, Reference: bp.Number, Row: ruleRow(bp), Extensions: bp.Extensions}
	}
	return out, nil
}

// extensions checks a business partner's custom fields; the partners they
// refer to are this context's own.
func (p Ports) extensions() extensions.Writes { return partnerWrites(p.Schemas) }

func partnerWrites(schemas extensions.Schemas) extensions.Writes {
	return extensions.Writes{Entity: "business_partner", Schemas: schemas, References: References{}}
}

// Date is a calendar date as PostgreSQL renders it in JSON.
type Date struct{ time.Time }

// UnmarshalJSON reads "2006-01-02".
func (d *Date) UnmarshalJSON(b []byte) error {
	t, err := time.Parse(`"2006-01-02"`, string(b))
	d.Time = t
	if err != nil {
		return fmt.Errorf("partner: parse date: %w", err) // the parse error quotes the input
	}
	return nil
}

// MarshalJSON writes "2006-01-02".
func (d Date) MarshalJSON() ([]byte, error) { return []byte(d.Format(`"2006-01-02"`)), nil }

// SupplierCompany is a row of partner.supplier_company.
type SupplierCompany struct {
	LegalEntityID           uuid.UUID `json:"legal_entity_id"`
	ReconciliationAccountID uuid.UUID `json:"reconciliation_account_id"`
	PaymentTermCode         string    `json:"payment_term_code"`
	IsPostingBlocked        bool      `json:"is_posting_blocked"`
	IsPaymentBlocked        bool      `json:"is_payment_blocked"`
	WithholdingTaxCodes     []string  `json:"withholding_tax_codes"` // T46e
	PaymentMethods          []string  `json:"payment_methods"`       // in order (T45b)
	PlanningGroup           *string   `json:"planning_group"`        // T53b
}

// CustomerCompany is a row of partner.customer_company (T74a).
type CustomerCompany struct {
	LegalEntityID           uuid.UUID `json:"legal_entity_id"`
	ReconciliationAccountID uuid.UUID `json:"reconciliation_account_id"`
	PaymentTermCode         string    `json:"payment_term_code"`
	IsPostingBlocked        bool      `json:"is_posting_blocked"`
}

// Address is a row of partner.address.
type Address struct {
	ID          uuid.UUID `json:"id"`
	Purpose     string    `json:"purpose"`
	Line1       string    `json:"line1"`
	Line2       *string   `json:"line2"`
	City        string    `json:"city"`
	PostalCode  *string   `json:"postal_code"`
	Region      *string   `json:"region"`
	CountryCode string    `json:"country_code"`
	ValidFrom   Date      `json:"valid_from"`
	ValidTo     *Date     `json:"valid_to"`
}

// TaxIdentifier is a tax identifier, masked.
type TaxIdentifier struct {
	Scheme     string `json:"scheme"`
	ValueLast4 string `json:"value_last4"`
}

// Partner is a row of partner.business_partner with its roles, company
// data, addresses and masked tax identifiers.
type Partner struct {
	ID                uuid.UUID
	Number            string
	Kind              string
	Name              string
	LegalName         *string
	CountryCode       string
	Language          *string
	Status            string
	Extensions        map[string]any
	ExtensionsSchema  *int // the custom field schema version the extensions were written under (ADR-0046)
	Roles             []string
	SupplierCompanies []SupplierCompany
	CustomerCompanies []CustomerCompany // ordered by legal entity id (T74a)
	Addresses         []Address
	TaxIdentifiers    []TaxIdentifier
	// LegalRegistration is the partner's legal registration, masked
	// (ADR-0061 As built A002), or nil.
	LegalRegistration *LegalRegistration
	// GroupCompanyID is the legal entity of the tenant the partner is, when
	// it is one of the group's companies: the trading partner the ledger
	// derives for lines naming the partner (ADR-0059 §4, T68c).
	GroupCompanyID *uuid.UUID
	// PersonalDataBlockedAt is when the partner's personal data was
	// blocked (ADR-0079 §11, T100b), or nil: its reads then answer it
	// masked to a caller without ReadBlockedPermission.
	PersonalDataBlockedAt *time.Time
	// PersonalDataDeletedAt is when a deletion run blanked the partner's
	// personal data (ADR-0079 §12, T100c), or nil; blanked, it is masked
	// no more: the markers are all that is left.
	PersonalDataDeletedAt *time.Time
	Version               int32
	CreatedAt             time.Time
	CreatedBy             uuid.UUID
	UpdatedAt             time.Time
	UpdatedBy             uuid.UUID
}

const partnerSelect = `SELECT p.id, p.number, p.kind, p.name, p.legal_name, p.country_code, p.language, p.status, p.extensions, p.extensions_schema,
		p.version, p.created_at, p.created_by, p.updated_at, p.updated_by,
		coalesce((SELECT array_agg(r.role ORDER BY r.role) FROM partner.partner_role r WHERE r.tenant_id = p.tenant_id AND r.partner_id = p.id), '{}'),
		coalesce((SELECT json_agg(json_build_object('legal_entity_id', s.legal_entity_id, 'reconciliation_account_id', s.reconciliation_account_id,
			'payment_term_code', s.payment_term_code, 'is_posting_blocked', s.is_posting_blocked, 'is_payment_blocked', s.is_payment_blocked,
			'payment_methods', s.payment_methods, 'planning_group', s.planning_group, 'withholding_tax_codes', coalesce((SELECT array_agg(w.code ORDER BY w.code) FROM partner.supplier_withholding w WHERE w.tenant_id = s.tenant_id
				AND w.partner_id = s.partner_id AND w.legal_entity_id = s.legal_entity_id AND w.is_active), '{}'))
			ORDER BY s.legal_entity_id) FROM partner.supplier_company s WHERE s.tenant_id = p.tenant_id AND s.partner_id = p.id), '[]'),
		coalesce((SELECT json_agg(json_build_object('id', a.id, 'purpose', a.purpose, 'line1', a.line1, 'line2', a.line2, 'city', a.city,
			'postal_code', a.postal_code, 'region', a.region, 'country_code', a.country_code, 'valid_from', a.valid_from, 'valid_to', a.valid_to)
			ORDER BY a.purpose, a.valid_from) FROM partner.address a WHERE a.tenant_id = p.tenant_id AND a.partner_id = p.id), '[]'),
		coalesce((SELECT json_agg(json_build_object('scheme', t.scheme, 'value_last4', t.value_last4) ORDER BY t.scheme)
			FROM partner.tax_identifier t WHERE t.tenant_id = p.tenant_id AND t.partner_id = p.id), '[]'),
		p.group_company_id,
		coalesce((SELECT json_agg(json_build_object('legal_entity_id', c.legal_entity_id, 'reconciliation_account_id', c.reconciliation_account_id,
			'payment_term_code', c.payment_term_code, 'is_posting_blocked', c.is_posting_blocked) ORDER BY c.legal_entity_id)
			FROM partner.customer_company c WHERE c.tenant_id = p.tenant_id AND c.partner_id = p.id), '[]'),
		p.personal_data_blocked_at, p.personal_data_deleted_at,
		(SELECT json_build_object('type', l.type, 'identifier_last4', l.identifier_last4, 'authority', l.authority, 'passport_country', l.passport_country)
			FROM partner.legal_registration l WHERE l.tenant_id = p.tenant_id AND l.partner_id = p.id)
	FROM partner.business_partner p`

func scanPartner(row pgx.Row) (Partner, error) {
	var p Partner
	err := row.Scan(&p.ID, &p.Number, &p.Kind, &p.Name, &p.LegalName, &p.CountryCode, &p.Language, &p.Status, &p.Extensions, &p.ExtensionsSchema,
		&p.Version, &p.CreatedAt, &p.CreatedBy, &p.UpdatedAt, &p.UpdatedBy, &p.Roles, &p.SupplierCompanies, &p.Addresses, &p.TaxIdentifiers,
		&p.GroupCompanyID, &p.CustomerCompanies, &p.PersonalDataBlockedAt, &p.PersonalDataDeletedAt, &p.LegalRegistration)
	return p, errs.Wrapf(err, "scan business partner")
}

// visible keeps the company data of legal entities the caller may act in.
func visible(p Partner, access authz.Access) Partner {
	kept := []SupplierCompany{}
	for _, s := range p.SupplierCompanies {
		if access.Allows(s.LegalEntityID) {
			kept = append(kept, s)
		}
	}
	p.SupplierCompanies = kept
	customers := []CustomerCompany{}
	for _, c := range p.CustomerCompanies {
		if access.Allows(c.LegalEntityID) {
			customers = append(customers, c)
		}
	}
	p.CustomerCompanies = customers
	return p
}

func getPartner(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Partner, error) {
	q := partnerSelect + ` WHERE p.id = $1`
	if lock {
		q += ` FOR UPDATE OF p`
	}
	p, err := scanPartner(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return p, problem.NotFoundOf("business partner")
	}
	if err != nil {
		return p, fmt.Errorf("partner: read business partner %s: %w", id, err)
	}
	return p, nil
}

// Warning is a finding recorded on a partner change.
type Warning struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Change is a row of partner.partner_change. Payload holds the requested
// values with sensitive ones sealed; Masked hides them.
type Change struct {
	ID        uuid.UUID
	Number    string
	Kind      string
	PartnerID uuid.UUID
	Payload   map[string]any
	Reason    string
	Warnings  []Warning
	// PossibleDuplicates are the existing partners a create change's
	// partner may duplicate, as they were when it was requested (T89a);
	// none on another change.
	PossibleDuplicates []Duplicate
	Status             string
	WorkflowRequestID  *uuid.UUID
	RequestedBy        uuid.UUID
	AppliedAt          *time.Time
	Version            int32
	CreatedAt          time.Time
	CreatedBy          uuid.UUID
	UpdatedAt          time.Time
	UpdatedBy          uuid.UUID
}

const changeColumns = `id, number, kind, partner_id, payload, reason, warnings, status, workflow_request_id, requested_by, applied_at,
	version, created_at, created_by, updated_at, updated_by, possible_duplicates`

func scanChange(row pgx.Row) (Change, error) {
	var c Change
	err := row.Scan(&c.ID, &c.Number, &c.Kind, &c.PartnerID, &c.Payload, &c.Reason, &c.Warnings, &c.Status, &c.WorkflowRequestID,
		&c.RequestedBy, &c.AppliedAt, &c.Version, &c.CreatedAt, &c.CreatedBy, &c.UpdatedAt, &c.UpdatedBy, &c.PossibleDuplicates)
	return c, errs.Wrapf(err, "scan partner change")
}

func getChange(ctx context.Context, tx pgx.Tx, id uuid.UUID, lock bool) (Change, error) {
	q := `SELECT ` + changeColumns + ` FROM partner.partner_change WHERE id = $1`
	if lock {
		q += ` FOR UPDATE`
	}
	c, err := scanChange(tx.QueryRow(ctx, q, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, problem.NotFoundOf("partner change")
	}
	if err != nil {
		return c, fmt.Errorf("partner: read partner change %s: %w", id, err)
	}
	return c, nil
}

// Masked returns the payload without sealed values and fingerprints.
func (c Change) Masked() map[string]any {
	m, _ := mask(c.Payload).(map[string]any) // payloads are JSON objects
	return m
}

func mask(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if strings.HasSuffix(k, "_cipher") || strings.HasSuffix(k, "_fingerprint") {
				continue
			}
			out[k] = mask(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, val := range x {
			out[i] = mask(val)
		}
		return out
	}
	return v
}

// BankAccount is a row of partner.bank_account, masked.
type BankAccount struct {
	ID              uuid.UUID
	PartnerID       uuid.UUID
	Purpose         string
	AccountLast4    string
	AccountScheme   string
	BIC             *string
	BankCountryCode string
	HolderName      string
	ValidFrom       time.Time
	ValidTo         *time.Time
	PartnerChangeID uuid.UUID
	// InstitutionNumber and TransitNumber are a Canadian account's bank
	// (scheme ca, T45d); nil for other schemes.
	InstitutionNumber *string
	TransitNumber     *string
	CreatedAt         time.Time
	CreatedBy         uuid.UUID
	EndedAt           *time.Time
	EndedBy           *uuid.UUID
}

const bankColumns = `id, partner_id, purpose, account_last4, account_scheme, bic, bank_country_code, holder_name, valid_from, valid_to,
	partner_change_id, created_at, created_by, ended_at, ended_by, institution_number, transit_number`

func scanBank(row pgx.Row) (BankAccount, error) {
	var b BankAccount
	err := row.Scan(&b.ID, &b.PartnerID, &b.Purpose, &b.AccountLast4, &b.AccountScheme, &b.BIC, &b.BankCountryCode, &b.HolderName,
		&b.ValidFrom, &b.ValidTo, &b.PartnerChangeID, &b.CreatedAt, &b.CreatedBy, &b.EndedAt, &b.EndedBy, &b.InstitutionNumber, &b.TransitNumber)
	return b, errs.Wrapf(err, "scan bank account")
}

func getBank(ctx context.Context, tx pgx.Tx, partnerID, id uuid.UUID) (BankAccount, error) {
	b, err := scanBank(tx.QueryRow(ctx, `SELECT `+bankColumns+` FROM partner.bank_account WHERE id = $1 AND partner_id = $2`, id, partnerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return b, problem.NotFoundOf("bank account of this partner")
	}
	if err != nil {
		return b, fmt.Errorf("partner: read bank account %s of business partner %s: %w", id, partnerID, err)
	}
	return b, nil
}

// nextNumber issues the tenant's next number with the prefix (BP or PC):
// the prefix and eight digits (numbering.Next).
func nextNumber(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, table, prefix string) (string, error) {
	n, err := numbering.Next(ctx, tx, tenant, "partner", table, prefix)
	return n, errs.Wrapf(err, "partner: number a %s", table)
}

func event(name string, aggregate uuid.UUID, aggregateType string, payload map[string]any) outbox.Event {
	return outbox.Event{Context: "partner", Name: name, AggregateType: aggregateType, AggregateID: aggregate, Payload: payload}
}

// toJSON turns a payload struct into the map stored on a change.
func toJSON(v any) map[string]any {
	b, _ := json.Marshal(v) // payload structs always encode
	var m map[string]any
	_ = json.Unmarshal(b, &m) // b was just encoded from a struct
	return m
}
