// Package registry verwaltet registrierte Broker und deren Instanzen.
package registry

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/cyrano-janus/osb-marketplace/internal/osbclient"
)

// Instance ist eine über den Marketplace provisionierte Instanz.
type Instance struct {
	ID          string                 `json:"id"`
	BrokerID    string                 `json:"broker_id"`
	ServiceID   string                 `json:"service_id"`
	ServiceName string                 `json:"service_name"`
	PlanID      string                 `json:"plan_id"`
	PlanName    string                 `json:"plan_name"`
	Name        string                 `json:"name"` // Anzeigename vom Nutzer
	CreatedAt   time.Time              `json:"created_at"`
	State       string                 `json:"state"` // in progress / succeeded / failed
	Operation   string                 `json:"operation,omitempty"`
	Params      map[string]interface{} `json:"params,omitempty"`
}

// Binding ist ein über den Marketplace erzeugtes Binding.
type Binding struct {
	ID            string                 `json:"id"`
	InstanceID    string                 `json:"instance_id"`
	Credentials   map[string]interface{} `json:"credentials,omitempty"`
	CreatedAt     time.Time              `json:"created_at"`
}

// Registry hält Broker, Instanzen und Bindings (in-memory; Persistenz später via StateStore-Interface).
type Registry struct {
	mu       sync.RWMutex
	brokers  map[string]*osbclient.Broker
	catalogs map[string]*osbclient.CatalogResponse
	instances map[string]*Instance
	bindings  map[string]*Binding
}

func New() *Registry {
	return &Registry{
		brokers:   map[string]*osbclient.Broker{},
		catalogs:  map[string]*osbclient.CatalogResponse{},
		instances: map[string]*Instance{},
		bindings:  map[string]*Binding{},
	}
}

func NewID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// RegisterBroker validiert (Catalog-Abruf) und nimmt einen Broker auf.
func (r *Registry) RegisterBroker(name, url, user, pass string) (*osbclient.Broker, error) {
	if name == "" || url == "" {
		return nil, fmt.Errorf("name und url sind erforderlich")
	}
	b := &osbclient.Broker{ID: NewID(), Name: name, URL: url, User: user, Pass: pass}
	cat, err := osbclient.New().GetCatalog(b)
	if err != nil {
		return nil, fmt.Errorf("catalog healthcheck fehlgeschlagen: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, existing := range r.brokers {
		if existing.Name == name {
			return nil, fmt.Errorf("broker mit Name %q existiert bereits", name)
		}
	}
	r.brokers[b.ID] = b
	r.catalogs[b.ID] = cat
	return b, nil
}

func (r *Registry) RemoveBroker(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, inst := range r.instances {
		if inst.BrokerID == id {
			return fmt.Errorf("broker hat noch aktive Instanzen")
		}
	}
	delete(r.brokers, id)
	delete(r.catalogs, id)
	return nil
}

type BrokerInfo struct {
	Broker    *osbclient.Broker
	Services  []osbclient.Service
}

func (r *Registry) ListBrokers() []BrokerInfo {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]BrokerInfo, 0, len(r.brokers))
	for id, b := range r.brokers {
		out = append(out, BrokerInfo{Broker: &osbclient.Broker{ID: b.ID, Name: b.Name, URL: b.URL}, Services: r.catalogs[id].Services})
	}
	return out
}

func (r *Registry) Broker(id string) (*osbclient.Broker, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.brokers[id]
	return b, ok
}

func (r *Registry) FindPlan(brokerID, serviceID, planID string) (*osbclient.Service, *osbclient.Plan, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cat, ok := r.catalogs[brokerID]
	if !ok {
		return nil, nil, fmt.Errorf("unbekannter broker")
	}
	for i := range cat.Services {
		s := &cat.Services[i]
		if s.ID == serviceID {
			for j := range s.Plans {
				p := &s.Plans[j]
				if p.ID == planID {
					return s, p, nil
				}
			}
			return nil, nil, fmt.Errorf("unbekannter plan")
		}
	}
	return nil, nil, fmt.Errorf("unbekannter service")
}

func (r *Registry) PutInstance(inst *Instance) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.instances[inst.ID] = inst
}

func (r *Registry) GetInstance(id string) (*Instance, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	inst, ok := r.instances[id]
	return inst, ok
}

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

func (r *Registry) ListInstances() []*Instance {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Instance, 0, len(r.instances))
	for _, v := range r.instances {
		out = append(out, v)
	}
	return out
}

func (r *Registry) PutBinding(b *Binding) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bindings[b.ID] = b
}

func (r *Registry) GetBinding(id string) (*Binding, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	b, ok := r.bindings[id]
	return b, ok
}

func (r *Registry) DeleteBinding(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.bindings, id)
}

func (r *Registry) ListBindingsByInstance(instanceID string) []*Binding {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*Binding
	for _, v := range r.bindings {
		if v.InstanceID == instanceID {
			out = append(out, v)
		}
	}
	return out
}

// ListBindings liefert alle Bindings (älteste zuerst).
func (r *Registry) ListBindings() []*Binding {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Binding, 0, len(r.bindings))
	for _, v := range r.bindings {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}
