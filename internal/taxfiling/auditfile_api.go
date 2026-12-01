package taxfiling

import (
	"bytes"
	"context"
	"encoding/hex"
	"fmt"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/operations"
	"github.com/mustie7iy/agentic-erp/internal/platform/apitypes"
)

// People names principals (identity context): an audit file's requester.
type People interface {
	PersonNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error)
}

// GenerateTaxAuditFile implements POST /v1/tax-audit-files.
func (e *Endpoints) GenerateTaxAuditFile(ctx context.Context, req *gen.TaxAuditFileGenerate, _ gen.GenerateTaxAuditFileParams) (gen.GenerateTaxAuditFileRes, error) {
	op, err := e.RequestAuditFile(ctx, req.RegistrationID, req.From, req.To)
	if err != nil {
		return nil, err
	}
	return &gen.OperationHeaders{Location: gen.NewOptString("/v1/operations/" + op.ID.String()), Response: operations.ToAPI(op)}, nil
}

// GetTaxAuditFile implements GET /v1/tax-audit-files/{id}.
func (e *Endpoints) GetTaxAuditFile(ctx context.Context, params gen.GetTaxAuditFileParams) (gen.GetTaxAuditFileRes, error) {
	f, err := e.AuditFile(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	out, err := e.auditFilesToAPI(ctx, []AuditFile{f})
	if err != nil {
		return nil, err
	}
	return &out[0], nil
}

// ListTaxAuditFiles implements GET /v1/tax-audit-files.
func (e *Endpoints) ListTaxAuditFiles(ctx context.Context, params gen.ListTaxAuditFilesParams) (gen.ListTaxAuditFilesRes, error) {
	fs, next, err := e.AuditFiles(ctx, AuditFilesQuery{Registration: params.RegistrationID, Status: params.Status.Value,
		Page: apitypes.Page(params.OrderBy, params.PageSize, params.PageToken)})
	if err != nil {
		return nil, err
	}
	items, err := e.auditFilesToAPI(ctx, fs)
	if err != nil {
		return nil, err
	}
	page := &gen.TaxAuditFilePage{Items: items}
	if next != "" {
		page.NextPageToken = gen.NewOptString(next)
	}
	return page, nil
}

// GetTaxAuditFileContent implements GET /v1/tax-audit-files/{id}/content.
func (e *Endpoints) GetTaxAuditFileContent(ctx context.Context, params gen.GetTaxAuditFileContentParams) (gen.GetTaxAuditFileContentRes, error) {
	_, content, err := e.AuditFileContent(ctx, params.ID)
	if err != nil {
		return nil, err
	}
	return &gen.GetTaxAuditFileContentOK{Data: bytes.NewReader(content)}, nil
}

// auditFilesToAPI gives each file its companies' codes, each read once,
// and its requester's name.
func (e *Endpoints) auditFilesToAPI(ctx context.Context, fs []AuditFile) ([]gen.TaxAuditFile, error) {
	requesters := make([]uuid.UUID, len(fs))
	for i, f := range fs {
		requesters[i] = f.RequestedBy
	}
	names, err := e.People.PersonNames(ctx, requesters)
	if err != nil {
		return nil, fmt.Errorf("taxfiling: requesters of audit files: %w", err)
	}
	codes := map[uuid.UUID]string{}
	out := make([]gen.TaxAuditFile, len(fs))
	for i, f := range fs {
		companies := make([]gen.TaxAuditFileCompany, len(f.LegalEntities))
		for k, id := range f.LegalEntities {
			if _, ok := codes[id]; !ok {
				le, found, err := e.LegalEntities.Entity(ctx, id)
				if err != nil {
					return nil, err
				}
				if !found { // legal entities are never deleted, and Setup names only existing ones
					return nil, fmt.Errorf("taxfiling: no legal entity %s for audit file %s", id, f.ID)
				}
				codes[id] = le.Code
			}
			companies[k] = gen.TaxAuditFileCompany{LegalEntityID: id, CompanyCode: codes[id]}
		}
		out[i] = auditFileToAPI(f, companies, names[f.RequestedBy])
	}
	return out, nil
}

func auditFileToAPI(f AuditFile, companies []gen.TaxAuditFileCompany, requester string) gen.TaxAuditFile {
	out := gen.TaxAuditFile{ID: f.ID, RegistrationID: f.RegistrationID, RegistrationCode: f.RegistrationCode, Companies: companies, From: f.From,
		To: f.To, FormatVersion: f.FormatVersion, Status: f.Status, OperationID: f.OperationID, RequestedBy: f.RequestedBy,
		RequestedByName: requester, CreatedAt: f.CreatedAt, Version: f.Version}
	if f.SHA256 != nil {
		out.SHA256 = gen.NewOptString(hex.EncodeToString(f.SHA256))
	}
	if f.Size != nil {
		out.SizeBytes = gen.NewOptInt64(*f.Size)
	}
	if f.PurchaseLines != nil {
		out.PurchaseLines, out.SupplyLines, out.LedgerLines = gen.NewOptInt32(*f.PurchaseLines), gen.NewOptInt32(*f.SupplyLines), gen.NewOptInt32(*f.LedgerLines)
	}
	if f.FailureCode != nil {
		out.FailureCode = gen.NewOptString(*f.FailureCode)
	}
	if f.ReadyAt != nil {
		out.ReadyAt = gen.NewOptDateTime(*f.ReadyAt)
	}
	return out
}
