package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// HookKeyDocument is the answer to making a subscription or rotating its
// signing key (ADR-0041): the key, shown on this page once, in a field
// read only so it is selected and copied whole, with what to do with it,
// and the way to the subscription, whose page never shows it. The page is
// the POST's own answer, never a redirect's target, and like every page
// it is not stored (no-store): the key is in no address, cookie or log.
func HookKeyDocument(s Shell, k HookKeyPage) templ.Component {
	return Screen(s, hookKeyPage(k))
}

// hookKeyPage fills the document.
func hookKeyPage(k HookKeyPage) ds.DocumentPage {
	title, said := i18n.HookKeyCreatedTitle, i18n.HookKeyCreated
	if k.Rotated {
		title, said = i18n.HookKeyRotatedTitle, i18n.HookKeyRotated
	}
	facts := []ds.Fact{{Label: ds.M(i18n.HookEndpoint), Value: ds.Code(k.Endpoint)}}
	if k.PreviousUntil != nil {
		facts = append(facts, ds.Fact{Label: ds.M(i18n.HookPreviousUntil), Value: ds.DateTime(*k.PreviousUntil)})
	}
	field := ds.Field{ID: "hook-signing-key", Name: "hook_signing_key", Label: ds.M(i18n.HookKeyLabel), Help: ds.M(i18n.HookKeyHelp),
		Value: k.SigningKey, ReadOnly: true, Code: true, Wide: true,
		Attrs: templ.Attributes{"autocomplete": "off", "spellcheck": "false", "translate": "no"}}
	return ds.DocumentPage{
		Header: ds.PageHeader{
			Breadcrumb: ds.Breadcrumb{{Label: ds.M(i18n.HookTitle), Href: WebhooksPath}, {Label: ds.M(i18n.HookOne), Href: k.Path}},
			Title:      ds.M(title), Sub: ds.Raw(k.Endpoint), Facts: ds.Facts{Items: facts},
			Actions: ds.Button{Label: ds.M(i18n.HookKeyDone), Kind: ds.Primary, Href: k.Path, Attrs: templ.Attributes{"id": "hook-key-done"}},
		},
		Notice: ds.Message{Tone: ds.Warning, ID: "hook-key-once", Title: ds.M(i18n.HookKeyOnceTitle), Body: ds.M(said)},
		Body:   ds.Card{Title: ds.M(i18n.HookKeyLabel), Body: field},
	}
}
