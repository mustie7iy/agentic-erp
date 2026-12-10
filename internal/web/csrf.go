package web

import (
	"crypto/subtle"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui"
)

// The CSRF checks of the forms that carry a file (ADR-0052 §5), beside
// csrf itself (signin.go): csrfUpload for a multipart form held in memory
// (a bank's file, an entry's lines), csrfStream for one whose file is
// streamed (a captured document). They live here, apart from the screens
// that use them, because a change to them is a change to the workspace's
// security, which takes the full gates and not the screens' lighter ones
// (scripts/ci-changes.sh, 06 §6.5, ADR-0053 As built 2026-12-09).

// csrfUpload is csrf for the upload's multipart form: its body is read
// up to the largest file the API takes, in memory, and the token is
// checked as csrf checks it. A body too large is answered at once, with
// no API call: nothing is acted on before the token is checked.
func (s *Server) csrfUpload(next func(http.ResponseWriter, *http.Request, *person)) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		r.Body = http.MaxBytesReader(w, r.Body, maxUploadBody)
		var tooLarge *http.MaxBytesError
		if err := r.ParseMultipartForm(maxUploadBody); errors.As(err, &tooLarge) {
			s.render(w, r, http.StatusRequestEntityTooLarge, ui.Problem(s.chrome(r, i18n.UploadRefusedTitle), i18n.UploadRefusedTitle,
				i18n.UploadFileTooLarge, ui.BankPath, i18n.StatementBack))
			return
		}
		if !tokenOK(r.PostForm.Get(ui.CSRFField), p) {
			s.Log.WarnContext(r.Context(), "web: an upload without the session's CSRF token was refused", "path", r.URL.Path)
			s.refused(w, r)
			return
		}
		next(w, r, p)
	}
}

// tokenOK reports whether token is the session's CSRF token.
func tokenOK(token string, p *person) bool {
	return p.CSRF != "" && subtle.ConstantTimeCompare([]byte(token), []byte(p.CSRF)) == 1
}

// streamedForm is a multipart form read up to its file: the fields before
// it, and the file's part, unread (nil when none was chosen).
type streamedForm struct {
	fields url.Values
	file   *multipart.Part
}

// maxStreamedFields bounds the fields before the file: the form has three.
const maxStreamedFields = 8

// errStreamedForm is a form that is no capture form.
var errStreamedForm = errors.New("web: the form is not the capture's")

// csrfStream is csrf for a form whose file is streamed rather than held:
// its fields are read up to the file, which comes last, and the token is
// checked as csrf checks it before the file is read or anything is acted
// on. The whole body is bounded by the largest form; a form that is no
// such multipart form, or whose token is not the session's, is refused.
// csrfUpload, which holds a form of up to 4 MB in memory, stays for the
// statement and entry files.
func (s *Server) csrfStream(next func(http.ResponseWriter, *http.Request, *person, streamedForm)) func(http.ResponseWriter, *http.Request, *person) {
	return func(w http.ResponseWriter, r *http.Request, p *person) {
		r.Body = http.MaxBytesReader(w, r.Body, maxCaptureForm)
		form, err := readStreamed(r)
		if err != nil || !tokenOK(form.fields.Get(ui.CSRFField), p) {
			s.Log.WarnContext(r.Context(), "web: a streamed form without the session's CSRF token was refused", "path", r.URL.Path, "error", err)
			s.refused(w, r)
			return
		}
		next(w, r, p, form)
	}
}

// readStreamed reads a multipart form's fields up to its file part.
func readStreamed(r *http.Request) (streamedForm, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return streamedForm{}, errStreamedForm
	}
	form := streamedForm{fields: url.Values{}}
	for range maxStreamedFields {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return form, nil
		}
		if err != nil {
			return streamedForm{}, errStreamedForm
		}
		if part.FormName() == ui.FieldFile {
			if part.FileName() != "" {
				form.file = part
			}
			return form, nil
		}
		value, err := io.ReadAll(io.LimitReader(part, maxForm+1))
		if err != nil || len(value) > maxForm {
			return streamedForm{}, errStreamedForm
		}
		form.fields.Add(part.FormName(), string(value))
	}
	return streamedForm{}, errStreamedForm
}
