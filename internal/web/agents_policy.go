package web

import (
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The AI policy's page (getAiPolicy, getAiUsage; ADR-0036): whether the
// tenant's AI runs, the tenant's switch and the operators' suspension,
// the cap, where each alias routes, the models allowed and whether
// documents may go to models; under it a month's usage, the current one
// unless the address names another, per principal that called. Both reads
// are a person's alone (x-agent: false). With getCurrentPrincipal and the
// names four calls.

// agentAdminMonthShape is a month as getAiUsage takes it; agentAdminUsageMax
// the most principals the usage lists, the most costly first.
var agentAdminMonthShape = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

const agentAdminUsageMax = 50

// agentAdminPolicy is the AI policy's page with the usage of the month
// asked.
func (s *Server) agentAdminPolicy(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	pol, _, ok := s.agentAdminReadPolicy(w, r, p, m)
	if !ok {
		return
	}
	d := agentAdminPolicyOf(pol)
	if m.may(permAgentAdminPolicyManage) {
		d.Edit = ui.AIPolicyEditPath
	}
	if r.URL.Query().Get("done") == "changed" {
		d.Done = i18n.AgentAdminDoneChanged
	}
	ids, usage, status, ok := s.agentAdminUsage(w, r, p, m, &d)
	if !ok {
		return
	}
	if by, set := pol.UpdatedBy.Get(); set {
		ids = append(ids, by)
	}
	names := s.names(r.Context(), p, ids)
	d.UpdatedBy = names[pol.UpdatedBy.Value]
	if d.Usage != nil {
		for i, u := range usage {
			d.Usage.Rows[i].Who = names[u.PrincipalID]
		}
	}
	s.render(w, r, status, ui.AIPolicy(s.page(i18n.AgentAdminNavPolicy, ui.AIPolicyPath, p, m), d))
}

// agentAdminReadPolicy reads the policy with its ETag; ok is false when
// the answer is written: the API's refusal on a page of its own.
func (s *Server) agentAdminReadPolicy(w http.ResponseWriter, r *http.Request, p *person, m me) (gen.AiPolicy, string, bool) {
	res, err := s.API.GetAiPolicy(r.Context())
	got, ok := res.(*gen.AiPolicyHeaders)
	if !ok {
		s.agentAdminUnread(w, r, p, m, "getAiPolicy", res, err, i18n.AgentAdminPolicyRefused, ui.AgentSessionsPath)
		return gen.AiPolicy{}, "", false
	}
	return got.Response, got.ETag.Or(""), true
}

// agentAdminPolicyOf is the policy as its page shows it: each of the
// platform's aliases with where it routes, by alias, those the tenant's
// own routes set marked.
func agentAdminPolicyOf(pol gen.AiPolicy) ui.AgentAdminPolicyPage {
	d := ui.AgentAdminPolicyPage{Active: pol.Active, Enabled: pol.Enabled, Suspended: pol.Suspended, SuspendedReason: pol.SuspendedReason.Or(""),
		Documents: pol.DocumentsToModels, Cap: agentAdminMoney(pol.MonthlyCap), Models: pol.AllowedModels, Version: pol.Version,
		Updated: instantOf(pol.UpdatedAt)}
	for _, alias := range slices.Sorted(maps.Keys(pol.EffectiveRoutes)) {
		_, own := pol.Routes[alias]
		d.Routes = append(d.Routes, ui.AgentAdminRoute{Alias: alias, Model: pol.EffectiveRoutes[alias], Own: own})
	}
	return d
}

// agentAdminUsage reads the usage of the month asked onto the page, the
// most costly principals first, and answers the principals to name with
// the page's status; a month that is not one is said in its place (400),
// and so is the API's refusal (the policy shown, 200). ok is false when
// the answer is written.
func (s *Server) agentAdminUsage(w http.ResponseWriter, r *http.Request, p *person, m me, d *ui.AgentAdminPolicyPage) ([]uuid.UUID,
	[]gen.AiUsagePrincipal, int, bool) {
	d.Month = strings.TrimSpace(r.URL.Query().Get(ui.FieldAgentAdminMonth))
	if d.Month != "" && !agentAdminMonthShape.MatchString(d.Month) {
		d.MonthInvalid = true
		return nil, nil, http.StatusBadRequest, true
	}
	params := gen.GetAiUsageParams{}
	setString(&params.Month, d.Month)
	res, err := s.API.GetAiUsage(r.Context(), params)
	got, ok := res.(*gen.AiUsage)
	if !ok {
		d.UsageRefusal, ok = s.inPlace(w, r, p, m, i18n.AgentAdminProblems, "getAiUsage", res, err, i18n.AgentAdminUsageRefused, "usage-refusal")
		return nil, nil, http.StatusOK, ok
	}
	shown := got.Principals[:min(len(got.Principals), agentAdminUsageMax)]
	u := &ui.AgentAdminUsage{Month: got.Month, Calls: got.Calls, Cost: moneyOf(got.Cost), Cap: agentAdminMoney(got.MonthlyCap),
		More: len(got.Principals) - len(shown)}
	ids := make([]uuid.UUID, 0, len(shown))
	for _, pr := range shown {
		u.Rows = append(u.Rows, ui.AgentAdminUsageRow{Calls: pr.Calls, Input: pr.InputTokens, Output: pr.OutputTokens,
			CacheWrite: pr.CacheWriteTokens, CacheRead: pr.CacheReadTokens, Redactions: pr.Redactions, Cost: moneyOf(pr.Cost)})
		ids = append(ids, pr.PrincipalID)
	}
	d.Usage = u
	return ids, shown, http.StatusOK, true
}
