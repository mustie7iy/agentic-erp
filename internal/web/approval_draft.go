package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// A form kept across a step-up sign-in (T73d2 for a decision's text;
// ADR-0052 As built (step-up) for the forms of access administration).
// When the API answers a form's write with the RFC 9470 step-up
// challenge, the person is sent to sign in again and comes back to the
// form's page (ADR-0052 §5); what they typed would be lost on the way. It
// travels in the person's own browser, never in the web store (§6: no
// business data there, and the directory is global, not the tenant's
// region): sealed with the sessions' key (AES-256-GCM, so the browser can
// neither read nor change it), bound to the tenant and the person (a
// different person signing in on the same browser never sees it) and to
// the page it belongs to, for the sign-in's ten minutes, in
// SameSite=Strict, HttpOnly cookies, read once by that page, which draws
// its form filled in with a new idempotency key and the session's CSRF
// token, never sent: the person sends it again, one change one click
// (§7). It holds only the fields draftFields names for its form: never a
// CSRF token, an idempotency key or a secret. The version the form was
// typed at is sealed beside them, not as a field: a form drawn again at the
// version read now would undo, unseen, a change someone made while the
// person signed in again (ADR-0008), so a form whose object moved on is
// drawn as it is now, with that said, and what was typed is not kept.

// draftCookie is the prefix of the draft's cookies, draftChunk the most a
// cookie holds of it and draftChunks how many: the AI policy's longest
// form (50 models and 16 routes of 100 characters) or a comment's 2,000
// characters of four bytes are under 8,600 bytes, sealed and encoded
// under 11,600, within four cookies of 3,800 (each under a browser's
// 4,096 with its name and attributes).
const (
	draftCookie = "__Host-erp-draft-"
	draftChunk  = 3800
	draftChunks = 4
)

// The forms of access administration a draft keeps (the decisions' are
// their verbs, ui.Verb…). A company's grant asks no step-up today; its
// form keeps a draft like the role's, ready for when the product owner
// marks createCompanyAccess, and meanwhile for a multi-factor challenge.
// The ends of a role's or a company's grant, a role's permission granted
// or ended, and a segregation-of-duties rule made or ended ask one since
// the product owner's 2026-12-17.
const (
	draftUserRole       = "user-role"
	draftUserCompany    = "user-company"
	draftUserRoleEnd    = "user-role-end"
	draftUserCompanyEnd = "user-company-end"
	draftUserBlock      = "user-block"
	draftUserUnbind     = "user-unbind"
	draftUserBind       = "user-bind"
	draftAIPolicy       = "ai-policy"
	draftRoleGrant      = "role-grant"
	draftRoleGrantEnd   = "role-grant-end"
	draftSodRule        = "sod-rule"
	draftSodRuleEnd     = "sod-rule-end"
)

// draftFields are the fields each form's draft keeps, by form: what the
// person typed or chose, nothing the page supplies. The AI policy's
// confirmation of a widening is not kept: the person confirms again.
var draftFields = map[string][]string{
	ui.VerbApprove:      {ui.FieldComment},
	ui.VerbReject:       {ui.FieldComment},
	ui.VerbWithdraw:     {ui.FieldComment},
	draftUserRole:       {ui.FieldUserRole, ui.FieldUserFrom, ui.FieldUserTo},
	draftUserCompany:    {ui.FieldCompany, ui.FieldUserFrom, ui.FieldUserTo},
	draftUserRoleEnd:    {ui.FieldUserTo},
	draftUserCompanyEnd: {ui.FieldUserTo},
	draftUserBlock:      {ui.FieldUserReason},
	draftUserUnbind:     {ui.FieldUserReason},
	draftUserBind:       {ui.FieldUserProvider, ui.FieldUserBindSubject},
	draftAIPolicy:       slices.DeleteFunc(slices.Clone(agentAdminFormFields), func(f string) bool { return f == ui.FieldAgentAdminConfirm }),
	draftRoleGrant:      fieldNames(accessRoleGrantFields),
	draftRoleGrantEnd:   fieldNames(accessRoleEndFields),
	draftSodRule:        fieldNames(sodRuleFields),
	draftSodRuleEnd:     fieldNames(accessRoleEndFields),
}

// fieldNames are the names of a form's fields.
func fieldNames(fields []supplierField) []string {
	names := make([]string, 0, len(fields))
	for _, f := range fields {
		names = append(names, f.name)
	}
	return names
}

// draftAAD binds a sealed draft to its cookies, its tenant and its person.
func draftAAD(p *person) []byte {
	return []byte("erp-web draft\x00" + p.TenantID.String() + "\x00" + p.Subject)
}

// formDraft is a form not sent: the path of the page that draws it, where
// the sign-in comes back to; which of the page's forms; until when it is
// kept (Unix seconds); the version of its object it was typed at (its
// If-Match, "" for a form that makes something new); and its fields as
// typed.
type formDraft struct {
	Path    string            `json:"path"`
	Form    string            `json:"form"`
	Until   int64             `json:"until"`
	Version string            `json:"version,omitempty"`
	Fields  map[string]string `json:"fields"`
}

// keptAt reports whether the draft was typed at version, the one its page
// read now; otherwise the page draws its form as the object is, with
// movedMeanwhile.
func (d formDraft) keptAt(version string) bool { return d.Version == version }

// movedMeanwhile is the refusal a kept form's page shows, under title,
// when the form's object changed while the person signed in again: what
// they typed is not kept (keptAt). The workspace saw it, not the API, so
// it carries no code: the page shows none the API did not return.
func movedMeanwhile(title i18n.Key) *ui.Refusal {
	return &ui.Refusal{Title: title, Message: i18n.FormKeptMoved}
}

// keepDraft keeps the draft in the browser for the step-up sign-in the
// answer is about to start, replacing any other: only the fields its form
// keeps (draftFields). One too long for the cookies is not kept (logged):
// the page then comes back with its form empty.
func (s *Server) keepDraft(w http.ResponseWriter, r *http.Request, p *person, d formDraft) {
	kept := formDraft{Path: d.Path, Form: d.Form, Until: s.now().Add(signInTTL).Unix(), Version: d.Version, Fields: map[string]string{}}
	for _, name := range draftFields[d.Form] {
		if v, ok := d.Fields[name]; ok {
			kept.Fields[name] = v
		}
	}
	// HTML's characters as they are: a comment of 2,000 < is 2,000 bytes,
	// not 12,000.
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(kept) // strings and a number alone: it cannot fail
	value := base64.RawURLEncoding.EncodeToString(s.Store.Sealer.Seal(draftAAD(p), plain.Bytes()))
	if len(value) > draftChunk*draftChunks {
		s.Log.WarnContext(r.Context(), "web: a form too long for its cookies is not kept across a step-up sign-in", "path", d.Path, "form", d.Form)
		dropDraft(w)
		return
	}
	for i := range draftChunks {
		chunk := value[min(i*draftChunk, len(value)):min((i+1)*draftChunk, len(value))]
		if chunk == "" {
			http.SetCookie(w, cookie(draftCookie+strconv.Itoa(i), "", -1, http.SameSiteStrictMode))
			continue
		}
		http.SetCookie(w, cookie(draftCookie+strconv.Itoa(i), chunk, signInTTL, http.SameSiteStrictMode))
	}
	s.Log.InfoContext(r.Context(), "web: a form is kept across a step-up sign-in", "path", d.Path, "form", d.Form)
}

// dropDraft deletes the draft's cookies.
func dropDraft(w http.ResponseWriter) {
	for i := range draftChunks {
		http.SetCookie(w, cookie(draftCookie+strconv.Itoa(i), "", -1, http.SameSiteStrictMode))
	}
}

// keptDraft is the form the person typed on this page before a step-up
// sign-in, used once: ok is false for none. A draft for another page is
// left for it; one that does not open as this person's, is not whole or
// is past its ten minutes is deleted, and so is this page's once read.
func (s *Server) keptDraft(w http.ResponseWriter, r *http.Request, p *person) (formDraft, bool) {
	var value strings.Builder
	for i := range draftChunks {
		c, err := r.Cookie(draftCookie + strconv.Itoa(i))
		if err != nil {
			break
		}
		value.WriteString(c.Value)
	}
	if value.Len() == 0 {
		return formDraft{}, false
	}
	d, ok := s.openDraft(p, value.String())
	if ok && d.Path != r.URL.Path {
		return formDraft{}, false
	}
	dropDraft(w)
	return d, ok
}

// openDraft opens a kept draft: ok is false for one that is not this
// person's, not whole, or past its time.
func (s *Server) openDraft(p *person, value string) (formDraft, bool) {
	sealed, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return formDraft{}, false
	}
	plain, err := s.Store.Sealer.Open(draftAAD(p), sealed)
	if err != nil {
		return formDraft{}, false
	}
	var d formDraft
	if err := json.Unmarshal(plain, &d); err != nil || !s.now().Before(time.Unix(d.Until, 0)) {
		return formDraft{}, false
	}
	return d, true
}

// formRefusal is refusal for a form's write that the API may answer with
// the step-up challenge (RFC 9470; ADR-0031 As built (step-up)): the
// person is sent to sign in again with the form kept (keepDraft), coming
// back to its page, d.Path, and ok is false. A challenge right after a
// step-up sign-in, which the provider did not make fresh or with a second
// factor, sends nobody round again: it is the refusal the form shows.
func (s *Server) formRefusal(w http.ResponseWriter, r *http.Request, p *person, operation string, res any, err error,
	d formDraft) (gen.Problem, bool) {
	u, ok := res.(*gen.UnauthorizedHeaders)
	if !ok || !stepUpAsked(u) {
		return s.refusal(w, r, p, operation, res, err)
	}
	if !s.stepsUp(p, u) {
		s.Log.WarnContext(r.Context(), "web: the API asked for a step-up again right after one", unanswered(operation, res, nil)...)
		return u.Response, true
	}
	s.keepDraft(w, r, p, d)
	s.signInAgain(w, r, p, u, d.Path)
	return gen.Problem{}, false
}
