package ui

import "github.com/a-h/templ"

// metricComponents are the lane metrics's screens and their parts, with the
// variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func metricComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}
