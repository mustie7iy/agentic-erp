package web

import (
	"net/http"
	"net/url"
	"slices"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The subscriptions' list and a subscription's page (ADR-0041). The page
// reads the subscription and a page of its deliveries: with
// getCurrentPrincipal three calls. Its actions are real forms with the
// subscription's ETag as If-Match and their own idempotency keys, so a
// double click or a resubmit replays the first answer.

// The list's status tabs in order, those not deleted first (the API's
// own default, the tab of ui.MetricAll), and their labels; the
// deliveries' statuses a filter may ask for.
var (
	hookViews          = []string{ui.MetricAll, "active", "paused", "disabled", "deleted"}
	hookViewLabels     = []i18n.Key{i18n.HookTabCurrent, i18n.HookStatusActive, i18n.HookStatusPaused, i18n.HookStatusDisabled, i18n.HookStatusDeleted}
	hookDeliveryStates = []string{"pending", "delivered", "dead", "dropped"}
)

// hookList is the tenant's subscriptions by status, newest first.
func (s *Server) hookList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	tabs, asked := metricTabs(ui.WebhooksFor, q, hookViewLabels, hookViews)
	l := ui.HookList{Tabs: tabs, Status: asked}
	if m.may(permHookManage) {
		l.New = ui.NewWebhookPath
	}
	params := gen.ListWebhookSubscriptionsParams{PageSize: gen.NewOptInt32(hookPageSize)}
	setString(&params.Status, asked)
	setString(&params.PageToken, q.Get(ui.FieldPage))
	status := http.StatusOK
	res, err := s.API.ListWebhookSubscriptions(r.Context(), params)
	if page, ok := res.(*gen.WebhookSubscriptionPage); ok {
		l.Rows, l.More = hookRows(page.Items), nextList(ui.WebhooksFor, q, page.NextPageToken)
	} else {
		prob, show := s.refusal(w, r, p, "listWebhookSubscriptions", res, err)
		if !show {
			return
		}
		l.Refusal, status = explainIn(i18n.HookProblems, i18n.HookRefused, prob, m), int(prob.Status)
	}
	s.render(w, r, status, ui.HookListPage(s.page(i18n.HookTitle, ui.WebhooksPath, p, m), l))
}

// hookRows are a page of subscriptions as the list shows them.
func hookRows(items []gen.WebhookSubscription) []ui.HookRow {
	out := make([]ui.HookRow, 0, len(items))
	for _, h := range items {
		out = append(out, ui.HookRow{Path: ui.WebhookPath(h.ID.String()), Description: h.Description, Endpoint: hookEndpoint(h.URL),
			Status: h.Status, Events: len(h.EventTypes), Failing: instantOf(h.FailingSince), Created: h.CreatedAt})
	}
	return out
}

// hookDocument is a subscription's page.
func (s *Server) hookDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	s.showHook(w, r, p, m, id, http.StatusOK, hookShown{})
}

// hookShown is what a subscription's page shows besides the
// subscription: the API's refusal of what was asked, and the replay's
// day typed with what is wrong with it and the key its form keeps
// (nothing was sent under it).
type hookShown struct {
	refused    *ui.Refusal
	since, key string
	sinceError i18n.Key
}

// showHook reads the subscription and renders its page with status: its
// actions fresh (its current ETag, new idempotency keys) and a page of
// its deliveries as the address filters them.
func (s *Server) showHook(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, shown hookShown) {
	res, err := s.API.GetWebhookSubscription(r.Context(), gen.GetWebhookSubscriptionParams{ID: id})
	got, ok := res.(*gen.GetWebhookSubscriptionOKHeaders)
	if !ok {
		s.hookUnread(w, r, p, m, "getWebhookSubscription", res, err, i18n.HookOneRefused, ui.WebhooksPath)
		return
	}
	v, q := got.Response, r.URL.Query()
	page := ui.HookPage{ID: v.ID.String(), Endpoint: hookEndpoint(v.URL), Description: v.Description, Status: v.Status, Events: v.EventTypes,
		DisabledReason: v.DisabledReason.Or(""), Failing: instantOf(v.FailingSince), PreviousUntil: instantOf(v.PreviousSecretExpiresAt),
		Created: v.CreatedAt, Updated: v.UpdatedAt, Done: hookDone[q.Get("done")], Queued: q.Get("queued"), Refusal: shown.refused,
		Audit: auditLink(m, v.ID)}
	hookForms(&page, v, p, m, got.ETag.Or(etag.Format(v.Version)), shown)
	if status, ok = s.hookDeliveries(w, r, p, m, v.ID, &page, status); !ok {
		return
	}
	s.render(w, r, status, ui.HookDocument(s.page(i18n.HookOne, ui.WebhooksPath, p, m), page))
}

// hookUnread answers a subscription or a delivery the API did not give:
// not found, or its refusal on a page of its own leading back (the API
// down is already answered).
func (s *Server) hookUnread(w http.ResponseWriter, r *http.Request, p *person, m me, op string, res any, err error, title i18n.Key,
	back string) {
	prob, show := s.refusal(w, r, p, op, res, err)
	if !show {
		return
	}
	if prob.Status == http.StatusNotFound {
		s.notFound(w, r)
		return
	}
	why := explainIn(i18n.HookProblems, title, prob, m)
	s.render(w, r, int(prob.Status), ui.RefusalScreen(s.page(title, ui.WebhooksPath, p, m), title, back, i18n.HookBack, *why))
}

// hookForms are the subscription's edit link and actions as its status
// allows them, for a person who may manage webhooks: an active one is
// pinged, paused, replayed, its key rotated or deleted; a paused one
// resumed in place of paused; a disabled one pinged, resumed, its key
// rotated or deleted (the API refuses its replay until it is resumed); a
// deleted one, or one of a status the API adds later, has none.
func hookForms(page *ui.HookPage, v gen.WebhookSubscription, p *person, m me, tag string, shown hookShown) {
	if !m.may(permHookManage) {
		page.Why = i18n.HookReadOnly
		return
	}
	form := func(verb string) *ui.HookAction {
		return &ui.HookAction{Action: ui.WebhookPath(v.ID.String()) + "/" + verb, CSRF: p.CSRF, ETag: tag, Key: uuid.NewString()}
	}
	switch v.Status {
	case "active", "paused":
		page.Replay = form(ui.HookReplay)
		page.Replay.Since, page.Replay.SinceError, page.Replay.Key = shown.since, shown.sinceError, keptOrNew(shown.key)
		if v.Status == "active" {
			page.Pause = form(ui.HookPause)
		} else {
			page.Resume = form(ui.HookResume)
		}
	case "disabled":
		page.Resume = form(ui.HookResume)
	default:
		page.Why = i18n.HookInactive
		return
	}
	page.Edit, page.Ping, page.Rotate, page.Delete = ui.WebhookEditPath(v.ID.String()), form(ui.HookPing), form(ui.HookRotate), form(ui.HookDelete)
}

// hookDeliveries reads a page of the subscription's deliveries, newest
// first, as the address filters them: by status and from the start of a
// day (UTC). A filter that is not one is said in their place and the page
// answers 400. ok is false when the answer is already written; a refusal
// is shown in their place.
func (s *Server) hookDeliveries(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, page *ui.HookPage, status int) (int, bool) {
	q := r.URL.Query()
	page.DeliveryStatus, page.DeliverySince = q.Get(ui.FieldStatus), q.Get(ui.FieldHookSince)
	params := gen.ListWebhookDeliveriesParams{ID: id, PageSize: gen.NewOptInt32(hookPageSize)}
	setString(&params.PageToken, q.Get(ui.FieldPage))
	since, bad := dateParam(page.DeliverySince)
	if page.DeliveryStatus != "" && !slices.Contains(hookDeliveryStates, page.DeliveryStatus) || bad != "" {
		page.DeliveriesInvalid = true
		return http.StatusBadRequest, true
	}
	setString(&params.Status, page.DeliveryStatus)
	if d, ok := since.Get(); ok {
		params.Since = gen.NewOptDateTime(d.UTC())
	}
	res, err := s.API.ListWebhookDeliveries(r.Context(), params)
	got, ok := res.(*gen.WebhookDeliveryPage)
	if !ok {
		page.DeliveriesRefusal, ok = s.inPlace(w, r, p, m, i18n.HookProblems, "listWebhookDeliveries", res, err, i18n.HookDeliveriesRefused,
			"deliveries-refusal")
		return status, ok
	}
	sub := id.String()
	for _, d := range got.Items {
		page.Deliveries = append(page.Deliveries, ui.HookDeliveryRow{Path: ui.WebhookDeliveryPath(sub, d.ID.String()), Type: d.Type,
			Status: d.Status, Occurred: d.OccurredAt, Attempts: d.Attempts, LastStatus: d.LastStatus.Or(0), Next: instantOf(d.NextAttemptAt)})
	}
	page.MoreDeliveries = nextList(ui.WebhookFor(sub), hookDeliveryQuery(q), got.NextPageToken)
	return status, true
}

// hookDeliveryQuery is the address's query a next page of deliveries
// keeps: its filters, not what was just done.
func hookDeliveryQuery(q url.Values) url.Values {
	out := url.Values{}
	for _, k := range []string{ui.FieldStatus, ui.FieldHookSince} {
		if v := q.Get(k); v != "" {
			out.Set(k, v)
		}
	}
	return out
}
