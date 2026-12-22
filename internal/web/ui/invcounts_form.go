package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// NewInvCount is the form of a new count document
// (createPhysicalInventoryDocument): a storage location, under its plant,
// the stock type counted (V356) and the materials counted there by their
// numbers. The API freezes each
// one's book quantity and blocks its postings there until the document
// is closed; every rule is its own (a material kept there, valued, not
// counted by another open document).
func NewInvCount(s Shell, f InvCountForm) templ.Component {
	return Screen(s, invCountFormPage(f))
}

// invCountFormPage fills the page: no form for a person who may not
// create count documents.
func invCountFormPage(f InvCountForm) templ.Component {
	header := ds.PageHeader{
		Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.InvCountTitle), Href: CountsPath}, {Label: ds.M(i18n.InvCountNew)}},
		Title:      ds.M(i18n.InvCountNew), Sub: ds.M(i18n.InvCountNewLead),
	}
	if f.Barred {
		return barredPage(header, i18n.InvCountBarredTitle, i18n.InvCountBarred)
	}
	var notice templ.Component
	if f.Refusal != nil {
		notice = RefusalMessage(*f.Refusal)
	}
	return ds.FormPage{Header: header, Notice: notice, Form: invCountForm(f)}
}

// invCountForm is the form: a real form posting the CSRF token and its
// own idempotency key, the storage location, the stock type counted and
// the materials' numbers.
func invCountForm(f InvCountForm) ds.Form {
	location := msgError(ds.Field{Kind: ds.SelectField, ID: "invcount-new-location", Name: FieldInvCountLocation, Label: ds.M(i18n.InvCountLocation),
		Help: ds.M(i18n.InvCountLocationHint), Required: true,
		Options: append([]ds.Option{{Value: "", Label: ds.M(i18n.InvCountLocationChoose)}}, options(f.Locations)...)}, f.LocationError)
	materials := ds.Field{Kind: ds.TextAreaField, ID: "invcount-new-materials", Name: FieldInvCountMaterials, Label: ds.M(i18n.InvCountMaterials),
		Help: ds.M(i18n.InvCountMaterialsHint), Value: f.Materials, Required: true, Wide: true, Code: true, Attrs: templ.Attributes{"translate": "no"}}
	stockTypes := make([]ds.Option, 0, len(f.StockTypes))
	for _, o := range f.StockTypes {
		stockTypes = append(stockTypes, ds.Option{Value: o.Value, Label: labelMsg(o.Label), Selected: o.Selected})
	}
	stock := msgError(ds.Field{Kind: ds.SelectField, ID: "invcount-new-stock-type", Name: FieldInvCountStockType, Label: ds.M(i18n.InvCountStockType),
		Help: ds.M(i18n.InvCountStockTypeHint), Options: stockTypes}, f.StockTypeError)
	switch {
	case f.Unknown != "":
		materials.Error = ds.M(i18n.InvCountMaterialsUnknown, f.Unknown)
	case f.MaterialsError != "":
		materials.Error = ds.M(f.MaterialsError)
	}
	return ds.Form{Action: NewCountPath, CSRF: f.CSRF, Hidden: []ds.Hidden{{Name: FieldIdempotency, Value: f.Key}},
		Sections: []ds.Section{{Title: ds.M(i18n.InvCountWhat), Fields: []ds.Field{location, stock, materials}}},
		Actions: ds.Group(ds.Button{Label: ds.M(i18n.InvCountCreate), Kind: ds.Primary, Submit: true},
			ds.Button{Label: ds.M(i18n.InvCountBack), Href: CountsPath})}
}
