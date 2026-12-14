package web

import (
	"context"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The integration messages (listWMSMessages, listTMSMessages,
// listGTSMessages; batch 123, lane connectors; ADR-0082 As built S2q,
// S2r, S2s): what the tenant exchanged with its warehouse, transport and
// trade compliance systems, a tab each, newest first as the API lists
// them, filtered by the kind's connector, the direction and the status,
// and by the outbound delivery or (WMS's alone) the purchase order the
// address names. Each row links its connector, its document and the
// material document it posted where the person may open them. The
// messages' bodies are not shown: the list says what happened to each,
// its problem's code and detail among it.

// connMsgKinds are the tabs, in order, and connMsgStatuses each kind's
// statuses (open enumerations, in the API's words).
var (
	connMsgKinds    = []string{ui.ConnKindWMS, ui.ConnKindTMS, ui.ConnKindGTS}
	connMsgStatuses = map[string]map[string]i18n.Key{
		ui.ConnKindWMS: {"pending": i18n.ConnMsgPending, "sent": i18n.ConnMsgSent, "failed": i18n.ConnMsgFailed, "posted": i18n.ConnMsgPosted,
			"refused": i18n.ConnMsgRefusedStatus},
		ui.ConnKindTMS: connMsgRecorded,
		ui.ConnKindGTS: connMsgRecorded,
	}
	connMsgRecorded = map[string]i18n.Key{"pending": i18n.ConnMsgPending, "sent": i18n.ConnMsgSent, "failed": i18n.ConnMsgFailed,
		"recorded": i18n.ConnMsgRecorded, "refused": i18n.ConnMsgRefusedStatus}
	connMsgStatusWords = map[string]i18n.Key{"pending": i18n.ConnMsgPending, "sent": i18n.ConnMsgSent, "failed": i18n.ConnMsgFailed,
		"posted": i18n.ConnMsgPosted, "recorded": i18n.ConnMsgRecorded, "refused": i18n.ConnMsgRefusedStatus}
	connMsgOps        = map[string]string{ui.ConnKindWMS: "listWMSMessages", ui.ConnKindTMS: "listTMSMessages", ui.ConnKindGTS: "listGTSMessages"}
	connMsgDirections = map[string]i18n.Key{"outbound": i18n.ConnMsgOutbound, "inbound": i18n.ConnMsgInbound}
	connMsgKindWords  = map[string]i18n.Key{"outbound_delivery": i18n.ConnMsgKindDelivery, "goods_issue": i18n.ConnMsgKindGoodsIssue,
		"inbound_receipt": i18n.ConnMsgKindReceipt, "goods_receipt": i18n.ConnMsgKindGoodsReceipt, "transport_request": i18n.ConnMsgKindTransport,
		"shipment": i18n.ConnMsgKindShipment, "screening_request": i18n.ConnMsgKindScreening, "screening_result": i18n.ConnMsgKindScreeningResult}
)

// connMsgQuery is what the address asks the messages' page for: the
// kind's tab and the API's filters; valid is false when a filter is not
// one (a kind without messages, an id that is none, a purchase order
// outside WMS's tab).
type connMsgQuery struct {
	kind                       string
	connector, delivery, order gen.OptUUID
	valid                      bool
}

// connMsgQueryOf reads the address's filters.
func connMsgQueryOf(kind string, f ui.ConnMsgFilters) connMsgQuery {
	q := connMsgQuery{kind: kind}
	var c, d, o bool
	q.connector, c = idParam(f.Connector)
	q.delivery, d = idParam(f.Delivery)
	q.order, o = idParam(f.Order)
	q.valid = c && d && o && ui.ConnHasMessages(kind) && (f.Order == "" || kind == ui.ConnKindWMS)
	return q
}

// connMessages is the messages' list of the address's kind, WMS's when
// it names none.
func (s *Server) connMessages(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	kind := q.Get(ui.FieldConnKind)
	if kind == "" {
		kind = ui.ConnKindWMS
	}
	f := ui.ConnMsgFilters{Connector: q.Get(ui.FieldConnConnector), Direction: q.Get(ui.FieldConnDirection), Status: q.Get(ui.FieldStatus),
		Delivery: q.Get(ui.FieldConnDelivery), Order: q.Get(ui.FieldConnOrder)}
	l := ui.ConnMsgList{Kind: kind, Filters: f, Tabs: connMsgTabs(kind), Directions: choices(connMsgDirections, f.Direction),
		Statuses: choices(connMsgStatuses[kind], f.Status)}
	shell := s.page(i18n.ConnMsgTitle, ui.IntegrationMessagesPath, p, m)
	mq := connMsgQueryOf(kind, f)
	if !mq.valid {
		l.Invalid = true
		s.render(w, r, http.StatusBadRequest, ui.ConnMessages(shell, l))
		return
	}
	l.Connectors = s.connOptions(r.Context(), kind, f.Connector)
	status, rows, next := s.connMsgRows(w, r, p, m, mq, f, &l)
	if status == 0 {
		return
	}
	l.Rows, l.More = connMsgRowsOf(rows, m), nextList(ui.ConnMessagesFor, q, next)
	s.render(w, r, status, ui.ConnMessages(shell, l))
}

// connMsgTabs are the kinds' tabs, each opening its kind's list without
// filters (a connector or a status is a kind's own).
func connMsgTabs(current string) []ui.StatusTab {
	out := make([]ui.StatusTab, 0, len(connMsgKinds))
	for _, k := range connMsgKinds {
		out = append(out, ui.StatusTab{Label: connKinds[k], Path: ui.ConnMessagesFor(url.Values{ui.FieldConnKind: {k}}), Current: k == current})
	}
	return out
}

// connOptions are the kind's connectors to filter by, by name; none when
// they could not be read (logged: the list is still shown).
func (s *Server) connOptions(ctx context.Context, kind, chosen string) []ui.Option {
	res, err := s.API.ListConnectors(ctx, gen.ListConnectorsParams{Kind: gen.NewOptString(kind), PageSize: gen.NewOptInt32(100),
		OrderBy: gen.NewOptString("name")})
	page, ok := res.(*gen.ConnectorPage)
	if !ok {
		s.Log.WarnContext(ctx, "web: the connectors to filter by could not be read", unanswered("listConnectors", res, err)...)
		return nil
	}
	out := make([]ui.Option, 0, len(page.Items))
	for _, c := range page.Items {
		out = append(out, ui.Option{Value: c.ID.String(), Text: c.Name, Selected: c.ID.String() == chosen})
	}
	return out
}

// connMsgRows reads a page of the kind's messages, as TMS's are written
// (a GTS message has the same fields, a WMS message a purchase order's
// and a material document's besides), the page's status (0 when the
// answer was written instead) and the next page's token; a refusal is
// put on the list.
func (s *Server) connMsgRows(w http.ResponseWriter, r *http.Request, p *person, m me, q connMsgQuery, f ui.ConnMsgFilters,
	l *ui.ConnMsgList) (int, []connMsg, gen.OptString) {
	ctx, size, token := r.Context(), gen.NewOptInt32(connPageSize), optional(r.URL.Query().Get(ui.FieldPage))
	var res any
	var err error
	switch q.kind {
	case ui.ConnKindWMS:
		res, err = s.API.ListWMSMessages(ctx, gen.ListWMSMessagesParams{ConnectorID: q.connector, Direction: optional(f.Direction),
			Status: optional(f.Status), OutboundDeliveryID: q.delivery, PurchaseOrderID: q.order, PageSize: size, PageToken: token})
	case ui.ConnKindTMS:
		res, err = s.API.ListTMSMessages(ctx, gen.ListTMSMessagesParams{ConnectorID: q.connector, Direction: optional(f.Direction),
			Status: optional(f.Status), OutboundDeliveryID: q.delivery, PageSize: size, PageToken: token})
	default: // ui.ConnKindGTS: connMsgQueryOf let no other kind through
		res, err = s.API.ListGTSMessages(ctx, gen.ListGTSMessagesParams{ConnectorID: q.connector, Direction: optional(f.Direction),
			Status: optional(f.Status), OutboundDeliveryID: q.delivery, PageSize: size, PageToken: token})
	}
	if rows, next, ok := connMsgsOf(res); ok {
		return http.StatusOK, rows, next
	}
	prob, show := s.refusal(w, r, p, connMsgOps[q.kind], res, err)
	if !show {
		return 0, nil, gen.OptString{}
	}
	l.Refusal = explainIn(i18n.ConnProblems, i18n.ConnMsgRefused, prob, m)
	return int(prob.Status), nil, gen.OptString{}
}

// connMsg is a message of any kind: TMS's fields (GTS's are the same)
// and WMS's own.
type connMsg struct {
	gen.TMSMessage
	order, material         gen.OptUUID
	orderNumber, materialNo string
}

// connMsgsOf are a page's messages and its next page's token; ok is false
// when res is no page.
func connMsgsOf(res any) (rows []connMsg, next gen.OptString, ok bool) {
	switch page := res.(type) {
	case *gen.WMSMessagePage:
		for _, w := range page.Items {
			rows = append(rows, connMsg{TMSMessage: gen.TMSMessage{ID: w.ID, ConnectorID: w.ConnectorID, ConnectorName: w.ConnectorName,
				Direction: w.Direction, MessageID: w.MessageID, Kind: w.Kind, LegalEntityID: w.LegalEntityID, CompanyCode: w.CompanyCode,
				OutboundDeliveryID: w.OutboundDeliveryID, OutboundDeliveryNumber: w.OutboundDeliveryNumber, PlantCode: w.PlantCode, Status: w.Status,
				Attempts: w.Attempts, NextAttemptAt: w.NextAttemptAt, LastErrorCode: w.LastErrorCode, ProblemCode: w.ProblemCode,
				ProblemDetail: w.ProblemDetail, CreatedAt: w.CreatedAt}, order: w.PurchaseOrderID, orderNumber: w.PurchaseOrderNumber.Or(""),
				material: w.MaterialDocumentID, materialNo: w.MaterialDocumentNumber.Or("")})
		}
		return rows, page.NextPageToken, true
	case *gen.TMSMessagePage:
		for _, t := range page.Items {
			rows = append(rows, connMsg{TMSMessage: t})
		}
		return rows, page.NextPageToken, true
	case *gen.GTSMessagePage:
		for _, g := range page.Items {
			rows = append(rows, connMsg{TMSMessage: gen.TMSMessage(g)})
		}
		return rows, page.NextPageToken, true
	}
	return nil, gen.OptString{}, false
}

// connMsgRowsOf are the messages as the list shows them: the connector,
// the outbound delivery or purchase order and the material document
// linked where the person may open them; the problem the last failed
// attempt's code, or the refusal's with its detail.
func connMsgRowsOf(msgs []connMsg, m me) []ui.ConnMsgRow {
	out := make([]ui.ConnMsgRow, 0, len(msgs))
	for _, c := range msgs {
		row := ui.ConnMsgRow{At: c.CreatedAt, Connector: c.ConnectorName, ConnectorPath: connPath(c.ConnectorID), Direction: labelOf(connMsgDirections, c.Direction),
			Kind: labelOf(connMsgKindWords, c.Kind), Status: labelOf(connMsgStatusWords, c.Status), State: c.Status, Company: c.CompanyCode.Or(""),
			Plant: c.PlantCode.Or(""), Attempts: c.Attempts, Problem: c.LastErrorCode.Or(c.ProblemCode.Or("")), Detail: c.ProblemDetail.Or(""),
			Material: c.materialNo}
		if next, ok := c.NextAttemptAt.Get(); ok {
			row.Next = &next
		}
		row.Document, row.DocumentPath = connMsgDocument(c, m)
		if id, ok := c.material.Get(); ok && m.may(permReadStock) {
			row.MaterialPath = ui.MovementPath(id.String())
		}
		out = append(out, row)
	}
	return out
}

// connMsgDocument is the document a message is about, its number and
// its page where the person may open it: the outbound delivery, else the
// purchase order.
func connMsgDocument(c connMsg, m me) (number, path string) {
	if id, ok := c.OutboundDeliveryID.Get(); ok {
		return c.OutboundDeliveryNumber.Or(""), connLinkIf(m.may(permReadShipping), ui.OutboundDeliveryPath, id)
	}
	if id, ok := c.order.Get(); ok {
		return c.orderNumber, connLinkIf(m.may(permReadOrders), ui.PurchaseOrderPath, id)
	}
	return c.OutboundDeliveryNumber.Or(c.orderNumber), ""
}

// connLinkIf is the page of id, "" when the person may not open it.
func connLinkIf(may bool, path func(string) string, id uuid.UUID) string {
	if !may {
		return ""
	}
	return path(id.String())
}
