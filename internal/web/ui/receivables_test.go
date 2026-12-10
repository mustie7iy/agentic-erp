package ui

import "github.com/a-h/templ"

// receivableComponents are the lane receivables's screens and their parts,
// with the variants their branches need: components() takes them in, so
// TestComponentsRender runs every write's error path. None yet.
func receivableComponents() map[string]templ.Component {
	return map[string]templ.Component{}
}
