package web

import (
	"sort"
	"strings"

	"github.com/cyrano-janus/osb-marketplace/internal/registry"
)

// instanceView ist eine Instance samt Bindings für die UI (ein Tabellenzeilen-Kontext).
type instanceView struct {
	registry.Instance
	BindingsList []registry.Binding
}

// newInstanceView flacht Instance + Bindings zu einer UI-Zeile zusammen.
func newInstanceView(in registry.Instance, bindings []registry.Binding) instanceView {
	return instanceView{Instance: in, BindingsList: bindings}
}

// serviceEntry ist ein Service in der brokerübergreifenden Gesamtliste.
type serviceEntry struct {
	Name        string
	Description string
	BrokerID    string // erster Broker, der ihn anbietet — Ziel des Katalog-Links
	BrokerName  string
	Brokers     int // Anzahl Broker mit diesem Service
	Plans       int
}

// unifiedServices fasst die Kataloge aller Broker zu einer nach Name sortierten
// Liste zusammen; derselbe Service auf mehreren Brokern erscheint einmal.
func unifiedServices(brokers []registry.BrokerInfo) []serviceEntry {
	byName := map[string]*serviceEntry{}
	order := []string{}
	for _, bi := range brokers {
		for _, svc := range bi.Services {
			key := strings.ToLower(svc.Name)
			if e, ok := byName[key]; ok {
				e.Brokers++
				continue
			}
			byName[key] = &serviceEntry{
				Name:        svc.Name,
				Description: svc.Description,
				BrokerID:    bi.Broker.ID,
				BrokerName:  bi.Broker.Name,
				Brokers:     1,
				Plans:       len(svc.Plans),
			}
			order = append(order, key)
		}
	}
	out := make([]serviceEntry, 0, len(order))
	for _, key := range order {
		out = append(out, *byName[key])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
