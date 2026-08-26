package web

import (
	"github.com/cyrano-janus/osb-marketplace/internal/registry"
)

// instanceView ist eine Instance samt Bindings für die UI (ein Tabellenzeilen-Kontext).
type instanceView struct {
	registry.Instance
	BindingsList []*registry.Binding
}

// newInstanceView flacht Instance + Bindings zu einer UI-Zeile zusammen.
func newInstanceView(in *registry.Instance, bindings []*registry.Binding) *instanceView {
	if bindings == nil {
		bindings = []*registry.Binding{}
	}
	return &instanceView{Instance: *in, BindingsList: bindings}
}
