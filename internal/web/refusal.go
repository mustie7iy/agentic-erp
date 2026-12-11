package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"slices"
	"strings"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// problemType is the body of every refusal of the typed client.
var problemType = reflect.TypeFor[gen.Problem]()

// problemOf is the problem an API answer carries. A refusal the contract
// declares response headers on (UnauthorizedHeaders, ConflictHeaders,
// TooManyRequestsHeaders, …) holds it as its Response; any other refusal
// is a Problem under its operation's name (ListLegalEntitiesForbidden, …).
func problemOf(res any) (gen.Problem, bool) {
	v := reflect.Indirect(reflect.ValueOf(res))
	if v.Kind() != reflect.Struct {
		return gen.Problem{}, false
	}
	if v.Type().ConvertibleTo(problemType) {
		return v.Convert(problemType).Interface().(gen.Problem), true
	}
	f := v.FieldByName("Response")
	if !f.IsValid() {
		return gen.Problem{}, false
	}
	p, ok := f.Interface().(gen.Problem)
	return p, ok
}

// unanswered is what a log line says of an API call that did not answer as
// the page expected: the operation, the status and code of the problem
// it answered (the type alone of any other answer) and the transport's
// error. Never the answer itself: a problem's detail and an answer of
// another shape can hold what the API showed the person (a party's name,
// an identity number, a bank account), and none of it belongs in a log
// (batch 117's review). Nor the query of the address called, which the
// transport's error quotes and which holds what the person typed (a
// name's prefix, a partner's number): the error is logged without it.
func unanswered(operation string, res any, err error) []any {
	return append([]any{"operation", operation}, answerAttrs(res, err)...)
}

// answerAttrs are unanswered's attributes after the operation.
func answerAttrs(res any, err error) []any {
	var attrs []any
	if prob, ok := problemOf(res); ok {
		attrs = append(attrs, "status", prob.Status, "code", prob.Code, "trace_id", prob.TraceID.Or(""))
	} else if res != nil {
		attrs = append(attrs, "answer_type", fmt.Sprintf("%T", res))
	}
	if err != nil {
		attrs = append(attrs, "error", withoutQuery(err))
	}
	return attrs
}

// withoutQuery is a transport error as a log may hold it: net/http's
// error names the whole address it called, so its query is cut and the
// method, the address's path and the cause are kept; any other error is
// itself.
func withoutQuery(err error) string {
	var ue *url.Error
	if !errors.As(err, &ue) {
		return err.Error()
	}
	address := ue.URL
	if u, perr := url.Parse(ue.URL); perr == nil {
		u.RawQuery, u.Fragment, u.User = "", "", nil
		address = u.String()
	} else if i := strings.IndexAny(address, "?#"); i >= 0 {
		address = address[:i]
	}
	return fmt.Sprintf("%s %q: %v", ue.Op, address, ue.Err)
}

// refusal is the API's refusal of a page's call when the person is to be
// told why: a problem with a 4xx status but 401 and 429. ok is false when
// the answer was written instead (apiFailed): the API unreachable, its 401,
// a rate limit, a server error or an answer that is no problem.
func (s *Server) refusal(w http.ResponseWriter, r *http.Request, p *person, operation string, res any, err error) (gen.Problem, bool) {
	prob, ok := problemOf(res)
	if err != nil || !ok || prob.Status < 400 || prob.Status >= 500 || prob.Status == http.StatusUnauthorized ||
		prob.Status == http.StatusTooManyRequests {
		s.apiFailed(w, r, p, operation, res, err)
		return gen.Problem{}, false
	}
	return prob, true
}

// segregation are the codes of refusals by segregation of duties: a rule
// barring permissions held together, or an object's own (whoever matched
// a bank line cannot approve its posting).
var segregation = []string{"identity.sod_conflict", "workflow.segregation_of_duties"}

// explain is a problem as the page says it (ADR-0052 §8): by its code in
// the person's language, the API's own title for a code the catalog does
// not hold, with the code and the trace id for support; a
// segregation-of-duties refusal lists the person's barred permissions
// (getCurrentPrincipal), a refused tax its figures and an outdated match
// its issues (decision D3).
func explain(title i18n.Key, prob gen.Problem, m me) *ui.Refusal {
	r := &ui.Refusal{Title: title, Message: i18n.Problems[prob.Code], Fallback: prob.Title, Code: prob.Code, Trace: prob.TraceID.Or("")}
	if slices.Contains(segregation, prob.Code) {
		r.Barred = m.Barred
	}
	if t, ok := prob.CalculatedTax.Get(); ok {
		r.Tax = taxFigures(t)
	}
	for _, is := range prob.MatchIssues {
		r.Issues = append(r.Issues, issueOf(is))
	}
	return r
}

// issueOf is a match's issue as the page shows it: its code in the
// person's words, the invoice's line it concerns, and the API's
// explanation, shown as data.
func issueOf(is gen.MatchIssue) ui.Issue {
	return ui.Issue{Label: labelOf(matchIssues, is.Code), Line: is.ItemNo.Or(0), Message: is.Message}
}

// taxFigures are a refused tax's figures as the page shows them
// (payables.tax_mismatch, ADR-0052 decision D3): in the person's words
// rather than the detail's English.
func taxFigures(t gen.CalculatedTax) *ui.TaxFigures {
	f := &ui.TaxFigures{Stated: moneyOf(t.Stated), Calculated: moneyOf(t.Calculated)}
	for _, c := range t.Codes {
		f.Codes = append(f.Codes, ui.CodeTax{Code: c.TaxCode, Tax: moneyOf(c.Tax)})
	}
	return f
}

// inPlace is the refusal of one of a page's reads, explained in the
// screen's words and shown in the read's place under its own id. ok is
// false when the answer was written instead (apiFailed).
func (s *Server) inPlace(w http.ResponseWriter, r *http.Request, p *person, m me, screen map[string]i18n.Key, operation string, res any, err error,
	title i18n.Key, id string) (*ui.Refusal, bool) {
	prob, show := s.refusal(w, r, p, operation, res, err)
	if !show {
		return nil, false
	}
	refused := explainIn(screen, title, prob, m)
	refused.ID = id
	return refused, true
}
