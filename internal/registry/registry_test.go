package registry

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func fakeBroker(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"services":[{"id":"s1","name":"rabbitmq","plans":[{"id":"p1","name":"small"}]}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestRegisterBrokerValidatesInput(t *testing.T) {
	r := New()
	if _, err := r.RegisterBroker(context.Background(), "", "http://x", "", ""); err == nil {
		t.Error("leerer Name muss abgelehnt werden")
	}
	if _, err := r.RegisterBroker(context.Background(), "n", "", "", ""); err == nil {
		t.Error("leere URL muss abgelehnt werden")
	}
}

func TestRegisterBrokerRejectsUnreachable(t *testing.T) {
	r := New()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := r.RegisterBroker(context.Background(), "kaputt", srv.URL, "", ""); err == nil {
		t.Fatal("Broker ohne funktionierenden Katalog darf nicht registriert werden")
	}
	if len(r.ListBrokers()) != 0 {
		t.Error("fehlgeschlagene Registrierung darf nichts hinterlassen")
	}
}

func TestRegisterBrokerRejectsDuplicateName(t *testing.T) {
	r := New()
	url := fakeBroker(t)
	if _, err := r.RegisterBroker(context.Background(), "b", url, "", ""); err != nil {
		t.Fatalf("erste Registrierung: %v", err)
	}
	if _, err := r.RegisterBroker(context.Background(), "b", url, "", ""); err == nil {
		t.Fatal("doppelter Name muss abgelehnt werden")
	}
}

// ListBrokers darf keine Credentials herausgeben, Broker() dagegen schon.
func TestListBrokersHidesCredentials(t *testing.T) {
	r := New()
	b, err := r.RegisterBroker(context.Background(), "b", fakeBroker(t), "user", "geheim")
	if err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}
	for _, bi := range r.ListBrokers() {
		if bi.Broker.User != "" || bi.Broker.Pass != "" {
			t.Error("ListBrokers gibt Credentials heraus")
		}
		if len(bi.Services) != 1 {
			t.Errorf("Services = %d, erwartet 1", len(bi.Services))
		}
	}
	full, ok := r.Broker(b.ID)
	if !ok || full.Pass != "geheim" {
		t.Errorf("Broker() = %+v, ok=%v", full, ok)
	}
	full.Pass = "manipuliert" // Kopie: darf die Registry nicht verändern
	again, _ := r.Broker(b.ID)
	if again.Pass != "geheim" {
		t.Error("Broker() gibt einen Zeiger auf den internen Zustand heraus")
	}
}

func TestRemoveBrokerGuardsInstances(t *testing.T) {
	r := New()
	b, err := r.RegisterBroker(context.Background(), "b", fakeBroker(t), "", "")
	if err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}
	r.PutInstance(Instance{ID: "i1", BrokerID: b.ID})
	err = r.RemoveBroker(b.ID)
	if !errors.Is(err, ErrBrokerBusy) {
		t.Fatalf("RemoveBroker = %v, erwartet ErrBrokerBusy", err)
	}
	r.DeleteInstance("i1")
	if err := r.RemoveBroker(b.ID); err != nil {
		t.Fatalf("RemoveBroker nach DeleteInstance: %v", err)
	}
	if len(r.ListBrokers()) != 0 {
		t.Error("Broker nicht entfernt")
	}
}

func TestFindPlan(t *testing.T) {
	r := New()
	b, err := r.RegisterBroker(context.Background(), "b", fakeBroker(t), "", "")
	if err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}
	svc, plan, err := r.FindPlan(b.ID, "s1", "p1")
	if err != nil || svc.Name != "rabbitmq" || plan.Name != "small" {
		t.Fatalf("FindPlan = %v, %v, %v", svc, plan, err)
	}
	if _, _, err := r.FindPlan(b.ID, "s1", "unbekannt"); err == nil {
		t.Error("unbekannter Plan muss Fehler ergeben")
	}
	if _, _, err := r.FindPlan(b.ID, "unbekannt", "p1"); err == nil {
		t.Error("unbekannter Service muss Fehler ergeben")
	}
	if _, _, err := r.FindPlan("kein-broker", "s1", "p1"); err == nil {
		t.Error("unbekannter Broker muss Fehler ergeben")
	}
}

func TestGetInstanceReturnsCopy(t *testing.T) {
	r := New()
	r.PutInstance(Instance{ID: "i1", State: "in progress"})
	inst, _ := r.GetInstance("i1")
	inst.State = "failed"
	again, _ := r.GetInstance("i1")
	if again.State != "in progress" {
		t.Fatalf("State = %q — GetInstance gibt den internen Zeiger heraus", again.State)
	}
	r.SetInstanceState("i1", "succeeded")
	again, _ = r.GetInstance("i1")
	if again.State != "succeeded" {
		t.Fatalf("SetInstanceState wirkungslos: %q", again.State)
	}
}

func TestDeleteInstanceRemovesBindings(t *testing.T) {
	r := New()
	r.PutInstance(Instance{ID: "i1"})
	r.PutBinding(Binding{ID: "b1", InstanceID: "i1"})
	r.PutBinding(Binding{ID: "b2", InstanceID: "i2"})
	r.DeleteInstance("i1")
	if r.CountBindingsByInstance("i1") != 0 {
		t.Error("Bindings der gelöschten Instanz sind noch da")
	}
	if len(r.ListBindings()) != 1 {
		t.Errorf("ListBindings = %d, erwartet 1", len(r.ListBindings()))
	}
}

func TestListInstancesNewestFirst(t *testing.T) {
	r := New()
	now := time.Now()
	r.PutInstance(Instance{ID: "alt", CreatedAt: now.Add(-time.Hour)})
	r.PutInstance(Instance{ID: "neu", CreatedAt: now})
	list := r.ListInstances()
	if len(list) != 2 || list[0].ID != "neu" {
		t.Fatalf("Reihenfolge = %+v", list)
	}
}

func TestListBindingsOldestFirst(t *testing.T) {
	r := New()
	now := time.Now()
	r.PutBinding(Binding{ID: "neu", InstanceID: "i1", CreatedAt: now})
	r.PutBinding(Binding{ID: "alt", InstanceID: "i1", CreatedAt: now.Add(-time.Hour)})
	for _, list := range [][]Binding{r.ListBindings(), r.ListBindingsByInstance("i1")} {
		if len(list) != 2 || list[0].ID != "alt" {
			t.Fatalf("Reihenfolge = %+v", list)
		}
	}
}

func TestInstanceDisplayName(t *testing.T) {
	if got := (Instance{ID: "abc"}).DisplayName(); got != "abc" {
		t.Errorf("DisplayName ohne Name = %q", got)
	}
	if got := (Instance{ID: "abc", Name: "meins"}).DisplayName(); got != "meins" {
		t.Errorf("DisplayName = %q", got)
	}
}

func TestNewIDIsUnique(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 1000; i++ {
		id := NewID()
		if len(id) != 16 {
			t.Fatalf("ID-Länge = %d, erwartet 16", len(id))
		}
		if seen[id] {
			t.Fatalf("doppelte ID %q", id)
		}
		seen[id] = true
	}
}

// Parallelzugriff wie beim Auto-Polling der UI: unter -race muss das clean sein.
func TestConcurrentAccess(t *testing.T) {
	r := New()
	for i := 0; i < 20; i++ {
		r.PutInstance(Instance{ID: NewID(), State: "in progress", CreatedAt: time.Now()})
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for _, inst := range r.ListInstances() {
				r.SetInstanceState(inst.ID, "succeeded")
				_, _ = r.GetInstance(inst.ID)
				r.CountBindingsByInstance(inst.ID)
			}
			id := NewID()
			r.PutBinding(Binding{ID: id, InstanceID: "i1", Credentials: map[string]any{"uri": "x"}})
			_, _ = r.GetBinding(id)
			r.ListBindings()
			r.ListBrokers()
			if i%5 == 0 {
				r.DeleteBinding(id)
			}
		}(i)
	}
	wg.Wait()
}
