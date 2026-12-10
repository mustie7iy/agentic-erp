package ui

import "github.com/a-h/templ"

// taxComponents are the lane tax's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func taxComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}
