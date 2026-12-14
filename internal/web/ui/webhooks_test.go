package ui

import "github.com/a-h/templ"

// hookComponents are the lane webhooks's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func hookComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}
