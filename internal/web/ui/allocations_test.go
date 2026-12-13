package ui

import "github.com/a-h/templ"

// allocComponents are the lane allocations's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func allocComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}
