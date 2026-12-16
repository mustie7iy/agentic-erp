package ui

import (
	"github.com/a-h/templ"

	"github.com/mustie7iy/agentic-erp/internal/web/i18n"
	"github.com/mustie7iy/agentic-erp/internal/web/ui/ds"
)

// keptNotice is notice, after the message that the form below came back
// filled in as the person typed it, not sent, when kept: they signed in
// again for a step-up and check it and send it themselves (ADR-0052 As
// built (step-up)).
func keptNotice(kept bool, id string, notice templ.Component) templ.Component {
	if !kept {
		return notice
	}
	m := ds.Message{ID: id, Title: ds.M(i18n.FormKept)}
	if notice == nil {
		return m
	}
	return ds.Group(m, notice)
}
