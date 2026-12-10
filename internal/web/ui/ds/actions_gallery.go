package ds

import "github.com/a-h/templ"

// actions are the components of a document's actions and of what the
// server draws again: another party's text, one action as a form of its
// own, the choice of a file, and a part htmx asks for again.
func (s samples) actions() []Exhibit {
	reason := Field{Kind: TextAreaField, ID: "gallery-reason", Name: "comment", Label: Raw("Reason for rejecting"), Help: Raw("The requester sees it."),
		Error: Raw("Enter the reason for rejecting.")}
	approve := ActionForm{ID: "gallery-approve", Action: "#", CSRF: "sample-token", Hidden: []Hidden{{Name: "if_match", Value: `"3"`}},
		Submit: Button{Label: Raw("Approve invoice"), Kind: Primary}, Attrs: templ.Attributes{"data-sample": "action"}}
	reject := ActionForm{Action: "#", CSRF: "sample-token", Title: Raw("Reject"), Help: Raw("The invoice goes back to its requester."),
		Fields: []Field{reason}, Submit: Button{Label: Raw("Reject invoice")}}
	file := File(Field{ID: "gallery-file", Name: "file", Label: Raw("Document"), Help: Raw("A PDF or an image, at most 10 MB.")}, ".pdf,image/png")
	status := Status{Label: Raw("Reading the document"), Tone: Info}
	return []Exhibit{
		{"Data, DataLink, Inert, Count", Group(Facts{Rows: true, Items: []Fact{{Label: Raw("Title"), Value: Data("Laptops for the new team\n12 pieces")}, {Label: Raw("Reference"), Value: Data("")},
			{Label: Raw("Lines"), Value: Count(1284)}}}, DataLink{Text: "Gulf Star Retail (100482)", Href: "#"}, Inert(Code("PO-4500001207")), Inert(nil))},
		{"ActionForm", Group(approve, reject)},
		{"File", Group(file, File(Field{ID: "gallery-any-file", Label: Raw("Any file")}, ""))},
		{"Live", Group(Live{Get: "#", Every: 2, Status: true, Body: status}, Live{Get: "#", Body: Link{Label: Raw("Show the checks"), Href: "#"}},
			Live{Body: status}, Live{Get: "#", Every: 2}.Part(), liveStatus(status))},
	}
}
