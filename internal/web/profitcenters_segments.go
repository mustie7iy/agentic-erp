package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/a-h/templ"
	"github.com/google/uuid"

	"github.com/mustie7iy/agentic-erp/api/gen"
	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// Segments (IFRS 8 operating segments; ADR-0050): their list, a segment
// with its profit centers, a new one and its texts. A segment is created
// and changed at once: it changes nothing until a profit center names
// it, which is an approved change (a move, profitcenters_requests.go).

// The notices of what was just done to a segment.
var profitCtrSegmentDone = map[string]i18n.Key{"created": i18n.ProfitCtrSegmentDoneCreated, ui.ProfitCtrEdit: i18n.ProfitCtrSegmentDoneEdit}

// profitCtrSegmentList is the segments' list by code, as the code filters
// it.
func (s *Server) profitCtrSegmentList(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	q := r.URL.Query()
	l := ui.ProfitCtrSegmentList{Code: strings.ToUpper(strings.TrimSpace(q.Get(ui.FieldProfitCtrCode)))}
	if m.may(permChangeCenters) {
		l.New = ui.NewSegmentPath
	}
	params := gen.ListSegmentsParams{PageSize: gen.NewOptInt32(profitCtrPageSize), OrderBy: gen.NewOptString("code")}
	if l.Code != "" {
		params.Code = gen.NewOptString(l.Code)
	}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	status := http.StatusOK
	if l.Code != "" && !centerCode.MatchString(l.Code) {
		l.CodeError, status = i18n.ProfitCtrCodeInvalid, http.StatusBadRequest
	} else {
		res, err := s.API.ListSegments(r.Context(), params)
		page, ok := res.(*gen.SegmentPage)
		if !ok {
			prob, show := s.refusal(w, r, p, "listSegments", res, err)
			if !show {
				return
			}
			l.Refusal, status = explainIn(i18n.ProfitCtrProblems, i18n.ProfitCtrSegmentsRefused, prob, m), int(prob.Status)
		} else {
			for _, sg := range page.Items {
				l.Rows = append(l.Rows, ui.ProfitCtrSegmentRow{Path: ui.SegmentPath(sg.ID.String()), Code: sg.Code, Name: sg.Name,
					Description: sg.Description.Or("")})
			}
			l.More = nextList(ui.SegmentsFor, q, page.NextPageToken)
		}
	}
	s.render(w, r, status, ui.ProfitCtrSegments(s.page(i18n.ProfitCtrSegmentsTitle, ui.SegmentsPath, p, m), l))
}

// readProfitCtrSegment reads the segment and its ETag. ok is false when
// the answer is already written: not found, or the refusal on a page of
// its own.
func (s *Server) readProfitCtrSegment(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID) (gen.Segment, string, bool) {
	res, err := s.API.GetSegment(r.Context(), gen.GetSegmentParams{ID: id})
	return profitCtrDoc(s, w, r, p, m, profitCtrSegmentRead.of(res, err), profitCtrSegmentOf)
}

// profitCtrSegmentRead is the page of a segment the API did not give.
var profitCtrSegmentRead = profitCtrRead{op: "getSegment", title: i18n.ProfitCtrSegmentOne, list: ui.SegmentsPath, refused: i18n.ProfitCtrSegmentRefused,
	back: i18n.ProfitCtrSegmentBack}

// profitCtrSegmentOf is the segment getSegment gave.
func profitCtrSegmentOf(h *gen.GetSegmentOKHeaders) (gen.Segment, gen.OptString, int32) {
	return h.Response, h.ETag, h.Response.Version
}

// profitCtrSegmentDocument is a segment's page with a page of its profit
// centers, every status, by code.
func (s *Server) profitCtrSegmentDocument(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.whoami(w, r, p)
	if !ok {
		return
	}
	sg, _, ok := s.readProfitCtrSegment(w, r, p, m, id)
	if !ok {
		return
	}
	q := r.URL.Query()
	sp := ui.ProfitCtrSegmentPage{Code: sg.Code, Name: sg.Name, Description: sg.Description.Or(""), Audit: auditLink(m, id),
		Done:    profitCtrSegmentDone[q.Get("done")],
		Centers: ui.ProfitCentersFor(url.Values{ui.FieldProfitCtrSegment: {id.String()}, ui.FieldStatus: {ui.ProfitCtrStatusAll}})}
	if m.may(permChangeCenters) {
		sp.Edit = ui.SegmentEditPath(id.String())
	}
	params := gen.ListProfitCentersParams{SegmentID: gen.NewOptUUID(id), PageSize: gen.NewOptInt32(profitCtrPageSize), OrderBy: gen.NewOptString("code")}
	if v := q.Get(ui.FieldPage); v != "" {
		params.PageToken = gen.NewOptString(v)
	}
	res, err := s.API.ListProfitCenters(r.Context(), params)
	if page, ok := res.(*gen.ProfitCenterPage); ok {
		sp.Rows = profitCtrRows(page.Items, nil, nil)
		if next := page.NextPageToken.Or(""); next != "" {
			sp.More = ui.SegmentPath(id.String()) + "?" + with(without(q, "done"), ui.FieldPage, next).Encode()
		}
	} else if sp.RowsError, ok = s.inPlace(w, r, p, m, i18n.ProfitCtrProblems, "listProfitCenters", res, err, i18n.ProfitCtrRefused,
		"centers-refusal"); !ok {
		return
	}
	s.render(w, r, http.StatusOK, ui.ProfitCtrSegmentDocument(s.page(i18n.ProfitCtrSegmentOne, ui.SegmentsPath, p, m), sp))
}

// profitCtrSegmentBarred is a segment form's page for a person who may
// not change segments.
func profitCtrSegmentBarred(edit bool) func(ui.Shell) templ.Component {
	return func(sh ui.Shell) templ.Component {
		return ui.ProfitCtrSegmentFormPage(sh, ui.ProfitCtrSegmentForm{Edit: edit, Barred: true, Back: ui.SegmentsPath})
	}
}

// profitCtrSegmentMay reads the signed-in person; ok is false when the
// answer is written: the API's own, or the page that says with 403 that
// they may not change segments.
func (s *Server) profitCtrSegmentMay(w http.ResponseWriter, r *http.Request, p *person, edit bool) (me, bool) {
	m, ok := s.whoami(w, r, p)
	if ok && !m.may(permChangeCenters) {
		title := map[bool]i18n.Key{false: i18n.ProfitCtrSegmentNewTitle, true: i18n.ProfitCtrSegmentEditTitle}[edit]
		s.render(w, r, http.StatusForbidden, profitCtrSegmentBarred(edit)(s.page(title, ui.SegmentsPath, p, m)))
		return m, false
	}
	return m, ok
}

// profitCtrSegmentNew is the form of a new segment, empty.
func (s *Server) profitCtrSegmentNew(w http.ResponseWriter, r *http.Request, p *person) {
	m, ok := s.profitCtrSegmentMay(w, r, p, false)
	if !ok {
		return
	}
	s.showProfitCtrSegmentForm(w, r, p, m, http.StatusOK, ui.ProfitCtrSegmentForm{Action: ui.NewSegmentPath, Back: ui.SegmentsPath},
		profitCtrDraft{values: map[string]string{}})
}

// showProfitCtrSegmentForm renders a segment's form with status, holding
// what was typed and its key (keptOrNew).
func (s *Server) showProfitCtrSegmentForm(w http.ResponseWriter, r *http.Request, p *person, m me, status int, f ui.ProfitCtrSegmentForm, d profitCtrDraft) {
	f.CSRF, f.Key, f.Values, f.Errors, f.Refusal = p.CSRF, keptOrNew(d.key), d.values, d.errs, d.refusal
	title := map[bool]i18n.Key{false: i18n.ProfitCtrSegmentNewTitle, true: i18n.ProfitCtrSegmentEditTitle}[f.Edit]
	s.render(w, r, status, ui.ProfitCtrSegmentFormPage(s.page(title, ui.SegmentsPath, p, m), f))
}

// profitCtrSegmentCreate creates the segment (createSegment): done, its
// page says so; not valid or refused, the form says why and keeps what
// was typed.
func (s *Server) profitCtrSegmentCreate(w http.ResponseWriter, r *http.Request, p *person) {
	key, ok := s.formKey(w, r, ui.NewSegmentPath, i18n.ProfitCtrSegmentBack)
	if !ok {
		return
	}
	m, ok := s.profitCtrSegmentMay(w, r, p, false)
	if !ok {
		return
	}
	d := readProfitCtrDraft(r.PostForm)
	d.code()
	d.text(ui.FieldProfitCtrName, profitCtrMaxName, true)
	d.text(ui.FieldProfitCtrDescription, profitCtrMaxDescription, false)
	f := ui.ProfitCtrSegmentForm{Action: ui.NewSegmentPath, Back: ui.SegmentsPath}
	if !d.valid() {
		d.key = key
		s.showProfitCtrSegmentForm(w, r, p, m, http.StatusUnprocessableEntity, f, d)
		return
	}
	v := d.values
	body := gen.SegmentCreate{Code: v[ui.FieldProfitCtrCode], Name: v[ui.FieldProfitCtrName], Description: optText(v[ui.FieldProfitCtrDescription])}
	res, err := s.API.CreateSegment(r.Context(), &body, gen.CreateSegmentParams{IdempotencyKey: key})
	if got, ok := res.(*gen.SegmentHeaders); ok {
		http.Redirect(w, r, ui.SegmentPath(got.Response.ID.String())+"?done=created", http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "createSegment", res, err); show {
		d.refuse(prob, m, i18n.ProfitCtrSegmentCreateRefused)
		s.showProfitCtrSegmentForm(w, r, p, m, int(prob.Status), f, d)
	}
}

// profitCtrSegmentEdit is the form of a segment's texts, filled with
// what it holds.
func (s *Server) profitCtrSegmentEdit(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	m, ok := s.profitCtrSegmentMay(w, r, p, true)
	if !ok {
		return
	}
	s.showProfitCtrSegmentEdit(w, r, p, m, id, http.StatusOK, nil)
}

// showProfitCtrSegmentEdit reads the segment and renders the form of its
// texts with status, holding what was typed (d, nil for what it holds).
func (s *Server) showProfitCtrSegmentEdit(w http.ResponseWriter, r *http.Request, p *person, m me, id uuid.UUID, status int, d *profitCtrDraft) {
	sg, tag, ok := s.readProfitCtrSegment(w, r, p, m, id)
	if !ok {
		return
	}
	if d == nil {
		d = &profitCtrDraft{values: map[string]string{ui.FieldProfitCtrName: sg.Name, ui.FieldProfitCtrDescription: sg.Description.Or("")}}
	}
	s.showProfitCtrSegmentForm(w, r, p, m, status, ui.ProfitCtrSegmentForm{Edit: true, Action: ui.SegmentEditPath(id.String()), ETag: tag, Code: sg.Code,
		Back: ui.SegmentPath(id.String())}, *d)
}

// profitCtrSegmentUpdate changes the segment's texts (updateSegment), a
// merge patch of what differs from the segment as read: done, its page
// says so; not valid or refused, the form says why and keeps what was
// typed.
func (s *Server) profitCtrSegmentUpdate(w http.ResponseWriter, r *http.Request, p *person) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	ifMatch, key, ok := s.formFields(w, r, ui.SegmentPath(id.String()), i18n.ProfitCtrSegmentBack)
	if !ok {
		return
	}
	m, ok := s.profitCtrSegmentMay(w, r, p, true)
	if !ok {
		return
	}
	sg, _, ok := s.readProfitCtrSegment(w, r, p, m, id)
	if !ok {
		return
	}
	d := readProfitCtrDraft(r.PostForm)
	d.text(ui.FieldProfitCtrName, profitCtrMaxName, true)
	d.text(ui.FieldProfitCtrDescription, profitCtrMaxDescription, false)
	if !d.valid() {
		d.key = key
		s.showProfitCtrSegmentEdit(w, r, p, m, id, http.StatusUnprocessableEntity, &d)
		return
	}
	var body gen.SegmentUpdate
	if name := d.values[ui.FieldProfitCtrName]; name != sg.Name {
		body.Name = gen.NewOptString(name)
	}
	body.Description = profitCtrDescription(d.values[ui.FieldProfitCtrDescription], sg.Description)
	res, err := s.API.UpdateSegment(r.Context(), &body, gen.UpdateSegmentParams{ID: id, IfMatch: ifMatch, IdempotencyKey: key})
	if _, ok := res.(*gen.UpdateSegmentOKHeaders); ok {
		http.Redirect(w, r, ui.SegmentPath(id.String())+"?done="+ui.ProfitCtrEdit, http.StatusSeeOther)
		return
	}
	if prob, show := s.refusal(w, r, p, "updateSegment", res, err); show {
		d.refuse(prob, m, i18n.ProfitCtrSegmentUpdateRefused)
		s.showProfitCtrSegmentEdit(w, r, p, m, id, int(prob.Status), &d)
	}
}
