// Package registry verwaltet registrierte Broker und deren Instanzen.
package registry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/cyrano-janus/osb-marketplace/internal/osbclient"
)

// ErrBrokerBusy meldet eine Broker-Löschung, die noch aktive Instanzen hätte.
var ErrBrokerBusy = errors.New("broker hat noch aktive Instanzen")

// Instance ist eine über den Marketplace provisionierte Instanz.
type Instance struct {
	ID          string         `json:"id"`
	BrokerID    string         `json:"broker_id"`
	ServiceID   string         `json:"service_id"`
	ServiceName string         `json:"service_name"`
	PlanID      string         `json:"plan_id"`
	PlanName    string         `json:"plan_name"`
	Name        string         `json:"name"` // Anzeigename vom Nutzer
	CreatedAt   time.Time      `json:"created_at"`
	State       string         `json:"state"` // in progress / succeeded / failed
	Operation   string         `json:"operation,omitempty"`
	Params      map[string]any `json:"params,omitempty"`
}

// DisplayName liefert den Anzeigenamen fürs CF-Log (Nutzername, sonst ID).
func (i Instance) DisplayName() string {
	if i.Name != "" {
		return i.Name
	}
	return i.ID
}

// Binding ist ein über den Marketplace erzeugtes Binding.
type Binding struct {
	ID          string         `json:"id"`
	InstanceID  string         `json:"instance_id"`
	Credentials map[string]any `json:"credentials,omitempty"`
	CreatedAt   time.Time      `json:"created_at"`
}

// Registry hält Broker, Instanzen und Bindings (in-memory; Persistenz später via
// StateStore-Interface). Alle Methoden sind nebenläufig sicher; Instanzen und
// Bindings werden als Kopie herausgegeben, damit Aufrufer nicht am Zustand unter
// dem Lock vorbeischreiben. Die Maps darin (Params/Credentials) gelten als
// unveränderlich und werden geteilt.
type Registry struct {
	client *osbclient.Client

	mu        sync.RWMutex
	brokers   map[string]*osbclient.Broker
	catalogs  map[string]*osbclient.CatalogResponse
	instances map[string]*Instance
	bindings  map[string]*Binding
}

func New() *Registry {
	return &Registry{
		client:    osbclient.New(),
		brokers:   map[string]*osbclient.Broker{},
		catalogs:  map[string]*osbclient.CatalogResponse{},
		instances: map[string]*Instance{},
		bindings:  map[string]*Binding{},
	}
}

// NewID erzeugt eine 64-bit-Hex-ID für Instanzen, Bindings und Broker.
func NewID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic("crypto/rand nicht verfügbar: " + err.Error()) // laut Doku unmöglich
	}
	return hex.EncodeToString(b)
}

// RegisterBroker validiert (Catalog-Abruf) und nimmt einen Broker auf.
func (r *Registry) RegisterBroker(ctx context.Context, name, url, user, pass string) (*osbclient.Broker, error) {
	if name == "" || url == "" {
		return nil, fmt.Errorf("name und url sind erforderlich")
	}
	if r.nameTaken(name) { // vor dem Netzwerk-Call, spart den Healthcheck
		return nil, fmt.Errorf("broker mit Name %q existiert bereits", name)
	}
	b := &osbclient.Broker{ID: NewID(), Name: name, URL: url, User: user, Pass: pass}
	cat, err := r.client.GetCatalog(ctx, b)
	if err != nil {
		return nil, fmt.Errorf("catalog healthcheck fehlgeschlagen: %w", err)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.brokers { // erneut prüfen: Fetch lief ohne Lock
		if existing.Name == name {
			return nil, fmt.Errorf("broker mit Name %q existiert bereits", name)
		}
	}
	r.brokers[b.ID] = b
	r.catalogs[b.ID] = cat
	return &osbclient.Broker{ID: b.ID, Name: b.Name, URL: b.URL}, nil
}

func (r *Registry) nameTaken(name string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, existing := range r.brokers {
		if existing.Name == name {
			return true
		}
	}
	return false
}

// RemoveBroker entfernt einen Broker, solange keine Instanz mehr auf ihn zeigt.
func (r *Registry) RemoveBroker(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, inst := range r.instances {
		if inst.BrokerID == id {
			return ErrBrokerBusy
		}
	}
	delete(r.brokers, id)
	delete(r.catalogs, id)
	return nil
}

// BrokerInfo ist ein Broker samt zuletzt geladenem Katalog (ohne Credentials).
type BrokerInfo struct {
	Broker   *osbclient.Broker
	Services []osbclient.Service
}

// ListBrokers liefert alle Broker (nach Name sortiert) ohne Credentials.
func (r *Registry) ListBrokers() []BrokerInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]BrokerInfo, 0, len(r.brokers))
	for id, b := range r.brokers {
		cat, ok := r.catalogs[id]
		if !ok || cat == nil {
			continue // Broker ohne geladenen Catalog überspringen
		}
		out = append(out, BrokerInfo{
			Broker:   &osbclient.Broker{ID: b.ID, Name: b.Name, URL: b.URL},
			Services: cat.Services,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Broker.Name < out[j].Broker.Name })
	return out
}

// Broker liefert eine Kopie des Brokers inklusive Credentials (für Broker-Calls).
func (r *Registry) Broker(id string) (*osbclient.Broker, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.brokers[id]
	if !ok {
		return nil, false
	}
	cp := *b
	return &cp, true
}

// RefreshCatalog lädt den Katalog eines Brokers neu und aktualisiert den Cache.
func (r *Registry) RefreshCatalog(ctx context.Context, id string) (*osbclient.CatalogResponse, error) {
	b, ok := r.Broker(id)
	if !ok {
		return nil, fmt.Errorf("unbekannter broker")
	}
	cat, err := r.client.GetCatalog(ctx, b)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.brokers[id]; !ok {
		return nil, fmt.Errorf("unbekannter broker") // während des Fetch entfernt
	}
	r.catalogs[id] = cat
	return cat, nil
}

// FindPlan sucht Service und Plan im gecachten Katalog eines Brokers.
func (r *Registry) FindPlan(brokerID, serviceID, planID string) (*osbclient.Service, *osbclient.Plan, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cat, ok := r.catalogs[brokerID]
	if !ok || cat == nil {
		return nil, nil, fmt.Errorf("unbekannter broker")
	}
	for i := range cat.Services {
		s := &cat.Services[i]
		if s.ID != serviceID {
			continue
		}
		for j := range s.Plans {
			if p := &s.Plans[j]; p.ID == planID {
				return s, p, nil
			}
		}
		return nil, nil, fmt.Errorf("unbekannter plan")
	}
	return nil, nil, fmt.Errorf("unbekannter service")
}

func (r *Registry) PutInstance(inst Instance) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := inst
	r.instances[inst.ID] = &cp
}

func (r *Registry) GetInstance(id string) (Instance, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inst, ok := r.instances[id]
	if !ok {
		return Instance{}, false
	}
	return *inst, true
}

// SetInstanceState schreibt den Poll-Status unter dem Lock (kein Read-Modify-Write
// beim Aufrufer, der sonst mit parallelen Polls kollidiert).
func (r *Registry) SetInstanceState(id, state string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if inst, ok := r.instances[id]; ok {
		inst.State = state
	}
}

// DeleteInstance entfernt eine Instanz samt ihrer Bindings.
func (r *Registry) DeleteInstance(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.instances, id)
	for bid, b := range r.bindings {
		if b.InstanceID == id {
			delete(r.bindings, bid)
		}
	}
}

// ListInstances liefert alle Instanzen (neueste zuerst).
func (r *Registry) ListInstances() []Instance {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Instance, 0, len(r.instances))
	for _, v := range r.instances {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

func (r *Registry) PutBinding(b Binding) {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := b
	r.bindings[b.ID] = &cp
}

func (r *Registry) GetBinding(id string) (Binding, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.bindings[id]
	if !ok {
		return Binding{}, false
	}
	return *b, true
}

func (r *Registry) DeleteBinding(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.bindings, id)
}

// CountBindingsByInstance zählt die offenen Bindings einer Instanz.
func (r *Registry) CountBindingsByInstance(instanceID string) int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	n := 0
	for _, v := range r.bindings {
		if v.InstanceID == instanceID {
			n++
		}
	}
	return n
}

// ListBindingsByInstance liefert die Bindings einer Instanz (älteste zuerst).
func (r *Registry) ListBindingsByInstance(instanceID string) []Binding {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := []Binding{}
	for _, v := range r.bindings {
		if v.InstanceID == instanceID {
			out = append(out, *v)
		}
	}
	sortByCreated(out)
	return out
}

// ListBindings liefert alle Bindings (älteste zuerst).
func (r *Registry) ListBindings() []Binding {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Binding, 0, len(r.bindings))
	for _, v := range r.bindings {
		out = append(out, *v)
	}
	sortByCreated(out)
	return out
}

func sortByCreated(b []Binding) {
	sort.Slice(b, func(i, j int) bool { return b[i].CreatedAt.Before(b[j].CreatedAt) })
}
