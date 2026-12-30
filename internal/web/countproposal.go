package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/platform/etag"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The count planning agent's proposal, as an inventory controller decides
// it (ADR-0072, ADR-0082 As built S2e; docs/demo-script.md, Journey 5):
// asked from the counts due, read on the recommendation's page with its
// materials named, decided there (decideRecommendation, people's alone),
// and, once accepted, counted by the new count document's form filled
// with its materials. Deciding creates nothing: the count document is the
// person's own act. No other kind of recommendation is decided here: one
// whose acceptance does something (a replenishment order, V466) needs its
// own page to say so.

// The agent's proposal, by the object and kind it is recorded under, and
// the agent's name as a person asks for it.
const (
	countPlantObject  = "plant"
	countProposalKind = "count_proposal"
	countAgent        = "count-plan"
)

// countAgentReads are the permissions the count planning agent's tools
// read with, which asking for it needs beside permAgentRunRequest;
// TestCountAgentReadsAreTheAPIs holds the list to what the API requires.
var countAgentReads = []string{permReadStock, permReadMaterials}

// opCountMaterials names a proposal's materials.
var opCountMaterials = Operation{ID: "listMaterials", HiddenBy: permReadMaterials}

// countMaterialsMax is the page of the plant's materials a proposal's are
// named from, the API's largest: one beyond it keeps the number its line
// gives.
const countMaterialsMax = 500

// countLine is the line a proposal names a material by, which the agent's
// run holds the model to, word for word (countagent's candidate.text):
// the material's number, its plant and storage location, their ids, and
// why it is due. A line of another form is text like any other.
var countLine = regexp.MustCompile(`^Count (.+) at (\S+/\S+) \(material ([0-9a-f-]{36}), storage location ([0-9a-f-]{36})\): (.+)$`)

// isCountProposal says whether the recommendation is the count planning
// agent's proposal on a plant.
func isCountProposal(rc gen.Recommendation) bool {
	return rc.ObjectType == countPlantObject && rc.Kind == countProposalKind
}

// recommendationText is a recommendation's content as a list shows it: a
// count proposal's lines without the ids they carry.
func recommendationText(rc gen.Recommendation) string {
	if !isCountProposal(rc) {
		return rc.Content
	}
	lines := strings.Split(rc.Content, "\n")
	for i, l := range lines {
		if c := countLine.FindStringSubmatch(strings.TrimSpace(l)); c != nil {
			lines[i] = c[1] + " (" + c[2] + "): " + c[5]
		}
	}
	return strings.Join(lines, "\n")
}

// askCountAgent is the form that asks the count planning agent about the
// plant, filled in; "" for a person who may not ask it or follow its run,
// and for a plant or a company they do not see.
func (s *Server) askCountAgent(ctx context.Context, m me, plants []gen.OrgUnit, plant uuid.UUID) string {
	i := slices.IndexFunc(plants, func(u gen.OrgUnit) bool { return u.ID == plant })
	if i < 0 || !m.may(permAgentRunRequest) || !m.may(permReadRecommendations) ||
		slices.ContainsFunc(countAgentReads, func(perm string) bool { return !m.may(perm) }) {
		return ""
	}
	company, known := s.entities(ctx, m)[plants[i].LegalEntityID]
	if !known {
		return ""
	}
	return ui.NewAgentRunFor(url.Values{ui.FieldAgentRunAgent: {countAgent}, ui.FieldAgentRunParam + "company": {company.Code},
		ui.FieldAgentRunParam + "plant": {plants[i].Code}})
}

// countProposal is the count proposal as its page shows it, nil for any
// other recommendation: the materials its lines name, each by the number
// and description the API gives its id, the agent's reasons, the decision
// while it is open and, once accepted, the count of its materials.
func (s *Server) countProposal(r *http.Request, p *person, m me, got *gen.GetRecommendationOKHeaders, t typed, refused *ui.Refusal) *ui.CountProposal {
	v := got.Response
	if !isCountProposal(v) {
		return nil
	}
	c := &ui.CountProposal{Refusal: refused}
	if r.URL.Query().Get("done") == "decided" {
		c.Done = i18n.InvoiceDoneDecided
	}
	materials := s.countMaterials(r.Context(), m, v.ObjectID)
	var reasons []string
	for _, l := range strings.Split(v.Content, "\n") {
		found := countLine.FindStringSubmatch(strings.TrimSpace(l))
		if found == nil {
			reasons = append(reasons, l)
			continue
		}
		row := ui.CountProposalRow{Material: found[1], Place: found[2], Location: found[4], Why: found[5]}
		if mt, known := materials[found[3]]; known {
			row.Material, row.Description, row.Path, row.Serial = mt.Number, mt.Description, ui.MaterialPath(found[3]), mt.SerialManaged
		}
		c.Rows = append(c.Rows, row)
	}
	c.Reasons = strings.TrimSpace(strings.Join(reasons, "\n"))
	switch {
	case !v.Outcome.Set && m.may(permDecideRecommendations):
		c.Decide = &ui.RecommendationForm{Action: ui.RecommendationDecidePath(v.ID.String()), ID: "rec-" + v.ID.String(), CSRF: p.CSRF,
			ETag: got.ETag.Or(etag.Format(v.Version)), Key: uuid.NewString(), Outcome: t.outcome, Comment: t.text, OutcomeError: t.outcomeErr,
			CommentError: t.textErr}
	case !v.Outcome.Set:
		c.Why = i18n.RecNotYours
	case v.Outcome.Value == "accepted" && m.may(permInvCountWrite):
		c.Counts = countProposalCounts(v.ObjectID.String(), c.Rows)
	}
	return c
}

// countProposalCounts are the new count document's forms for the
// proposal's materials, one for each storage location in the proposal's
// order. A material with serial numbers is left out: the workspace's
// count takes a quantity alone, which the API refuses for it.
func countProposalCounts(plant string, rows []ui.CountProposalRow) []ui.CountProposalPlace {
	var out []ui.CountProposalPlace
	numbers := map[string][]string{}
	for _, row := range rows {
		if row.Serial {
			continue
		}
		if numbers[row.Location] == nil {
			out = append(out, ui.CountProposalPlace{Place: row.Place, Path: row.Location})
		}
		numbers[row.Location] = append(numbers[row.Location], row.Material)
	}
	for i := range out {
		out[i].Path = ui.NewInvCountFor(plant, out[i].Path, numbers[out[i].Path])
	}
	return out
}

// countMaterials are the plant's materials by id, a page of them, none
// for a person who may not read materials or when they could not be read:
// the proposal then names them by the numbers its lines give.
func (s *Server) countMaterials(ctx context.Context, m me, plant uuid.UUID) map[string]gen.Material {
	page, ok := listed[*gen.MaterialPage](ctx, s, m, permReadMaterials, "listMaterials", func() (any, error) {
		return s.API.ListMaterials(ctx, gen.ListMaterialsParams{PlantID: gen.NewOptUUID(plant), PageSize: gen.NewOptInt32(countMaterialsMax)})
	})
	if !ok {
		return nil
	}
	out := make(map[string]gen.Material, len(page.Items))
	for _, mt := range page.Items {
		out[mt.ID.String()] = mt
	}
	return out
}

// countProposalDecide records what the person did with a count proposal
// (decideRecommendation, human-only): done, its page says so and, when it
// was accepted, leads to the count; refused, the page is drawn as the
// proposal now stands with why and what was typed.
func (s *Server) countProposalDecide(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	page := ui.RecommendationPath(id.String())
	ifMatch, key, ok := s.formFields(w, r, page, i18n.AgentAdminNavRecommendations)
	if !ok {
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok || !s.countProposalNamed(w, r, p, m, id) {
		return
	}
	t := typed{outcome: r.PostForm.Get(ui.FieldOutcome), text: r.PostForm.Get(ui.FieldComment)}
	if !slices.ContainsFunc(ui.RecommendationOutcomes, func(o ui.Option) bool { return o.Value == t.outcome }) {
		t.outcomeErr = i18n.RecOutcomeNeeded
	}
	if t.textErr = reasonError(t.text, false); t.textErr != "" || t.outcomeErr != "" {
		s.showRecommendation(w, r, p, m, id, http.StatusUnprocessableEntity, t, nil)
		return
	}
	body := &gen.RecommendationDecide{Outcome: t.outcome}
	if t.text != "" {
		body.Comment = gen.NewOptString(t.text)
	}
	res, err := s.API.DecideRecommendation(r.Context(), body, gen.DecideRecommendationParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.DecideRecommendationOKHeaders); ok {
		http.Redirect(w, r, page+"?done=decided", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "decideRecommendation", res, err); show {
		s.showRecommendation(w, r, p, m, id, int(prob.Status), t, explainIn(i18n.CountProposalProblems, i18n.RefusalTitle, prob, m))
	}
}

// countProposalNamed says whether the id is a count proposal's, the one
// recommendation decided on its own page; otherwise the answer is written:
// not found for another recommendation, the read's refusal as its page
// says it.
func (s *Server) countProposalNamed(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) bool {
	res, err := s.API.GetRecommendation(r.Context(), gen.GetRecommendationParams{ID: id})
	got, ok := res.(*gen.GetRecommendationOKHeaders)
	switch {
	case !ok:
		s.agentAdminUnread(w, r, p, m, "getRecommendation", res, err, i18n.AgentAdminRecRefused, ui.RecommendationsPath)
		return false
	case !isCountProposal(got.Response):
		s.notFound(w, r)
		return false
	}
	return true
}
