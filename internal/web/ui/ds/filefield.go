package ds

import "github.com/a-h/templ"

// File is the field as the choice of a file to upload: its label, helper
// text and error as any field's, in a Form that is Multipart. Accept names
// the kinds of file the browser offers (".pdf,image/png"; "": any), which
// the server checks whatever was offered. A browser keeps no chosen file
// across a page, so the field has no value: a form shown again says so in
// its helper text.
func File(f Field, accept string) Field {
	f.Kind, f.Value, f.Unit, f.Code, f.ReadOnly = TextField, "", "", false, false
	attrs := templ.Attributes{"type": "file"}
	if accept != "" {
		attrs["accept"] = accept
	}
	f.Attrs = merge(attrs, f.Attrs)
	return f
}
