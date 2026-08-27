package osbclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// brokerFor startet einen Fake-Broker und liefert Client plus Broker-Konfiguration.
func brokerFor(t *testing.T, h http.HandlerFunc) (*Client, *Broker) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(), &Broker{ID: "b1", Name: "fake", URL: srv.URL + "/"} // trailing slash: muss getrimmt werden
}

func TestGetCatalog(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/catalog" {
			t.Errorf("Pfad = %q, erwartet /v2/catalog", r.URL.Path)
		}
		if got := r.Header.Get("X-Broker-API-Version"); got != APIVersion {
			t.Errorf("API-Version-Header = %q, erwartet %q", got, APIVersion)
		}
		_, _ = w.Write([]byte(`{"services":[{"id":"s1","name":"rabbitmq","tags":["amqp"],"plans":[{"id":"p1","name":"small"}]}]}`))
	})
	cat, err := c.GetCatalog(context.Background(), b)
	if err != nil {
		t.Fatalf("GetCatalog: %v", err)
	}
	if len(cat.Services) != 1 || cat.Services[0].Name != "rabbitmq" {
		t.Fatalf("Katalog = %+v", cat.Services)
	}
	if len(cat.Services[0].Tags) != 1 || cat.Services[0].Tags[0] != "amqp" {
		t.Errorf("Tags = %v, erwartet [amqp]", cat.Services[0].Tags)
	}
}

func TestGetCatalogSendsBasicAuth(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "u" || pass != "p" {
			t.Errorf("BasicAuth = (%q, %q, %v)", user, pass, ok)
		}
		_, _ = w.Write([]byte(`{"services":[]}`))
	})
	b.User, b.Pass = "u", "p"
	if _, err := c.GetCatalog(context.Background(), b); err != nil {
		t.Fatalf("GetCatalog: %v", err)
	}
}

func TestProvisionSync(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("Methode = %s", r.Method)
		}
		if got := r.URL.Query().Get("accepts_incomplete"); got != "true" {
			t.Errorf("accepts_incomplete = %q, erwartet true", got)
		}
		var req ProvisionRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("Body nicht dekodierbar: %v", err)
		}
		if req.ServiceID != "s1" || req.PlanID != "p1" {
			t.Errorf("Body = %+v", req)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{}`))
	})
	state, op, err := c.Provision(context.Background(), b, "i1",
		ProvisionRequest{ServiceID: "s1", PlanID: "p1"}, Display{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if state != StateSucceeded || op != "" {
		t.Errorf("state/op = %q/%q, erwartet %q/\"\"", state, op, StateSucceeded)
	}
}

// 202 muss "in progress" plus operation-Token ergeben — nicht "succeeded".
func TestProvisionAsyncReturnsInProgressWithOperation(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"operation":"task_10"}`))
	})
	state, op, err := c.Provision(context.Background(), b, "i1", ProvisionRequest{}, Display{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if state != StateInProgress {
		t.Errorf("state = %q, erwartet %q", state, StateInProgress)
	}
	if op != "task_10" {
		t.Errorf("operation = %q, erwartet task_10", op)
	}
}

// 202 ohne Body ist erlaubt: async, aber ohne Token.
func TestProvisionAsyncWithoutBody(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
	})
	state, op, err := c.Provision(context.Background(), b, "i1", ProvisionRequest{}, Display{})
	if err != nil {
		t.Fatalf("Provision: %v", err)
	}
	if state != StateInProgress || op != "" {
		t.Errorf("state/op = %q/%q", state, op)
	}
}

func TestProvisionConflict(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"description":"existiert"}`))
	})
	_, _, err := c.Provision(context.Background(), b, "i1", ProvisionRequest{}, Display{})
	if StatusOf(err) != http.StatusConflict {
		t.Fatalf("StatusOf = %d, erwartet 409 (err=%v)", StatusOf(err), err)
	}
}

func TestLastOperationPassesOperationToken(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/service_instances/i1/last_operation" {
			t.Errorf("Pfad = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("operation"); got != "task 10" {
			t.Errorf("operation = %q, erwartet 'task 10'", got)
		}
		_, _ = w.Write([]byte(`{"state":"in progress"}`))
	})
	state, err := c.LastOperation(context.Background(), b, "i1", "task 10", Display{Instance: "mein-rabbit"})
	if err != nil {
		t.Fatalf("LastOperation: %v", err)
	}
	if state != StateInProgress {
		t.Errorf("state = %q", state)
	}
}

func TestLastOperationGone(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusGone)
	})
	if _, err := c.LastOperation(context.Background(), b, "i1", "", Display{}); StatusOf(err) != http.StatusGone {
		t.Fatalf("StatusOf = %d, erwartet 410", StatusOf(err))
	}
}

func TestBindAndUnbind(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		wantPath := "/v2/service_instances/i1/service_bindings/bind1"
		if r.URL.Path != wantPath {
			t.Errorf("Pfad = %q, erwartet %q", r.URL.Path, wantPath)
		}
		switch r.Method {
		case http.MethodPut:
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"credentials":{"uri":"amqp://host:5672"}}`))
		case http.MethodDelete:
			if got := r.URL.Query().Get("service_id"); got != "s1" {
				t.Errorf("service_id = %q", got)
			}
			if got := r.URL.Query().Get("plan_id"); got != "p1" {
				t.Errorf("plan_id = %q", got)
			}
			_, _ = w.Write([]byte(`{}`))
		}
	})
	creds, err := c.Bind(context.Background(), b, "i1", "bind1", BindRequest{ServiceID: "s1", PlanID: "p1"}, Display{})
	if err != nil {
		t.Fatalf("Bind: %v", err)
	}
	if creds["uri"] != "amqp://host:5672" {
		t.Errorf("Credentials = %v", creds)
	}
	if err := c.Unbind(context.Background(), b, "i1", "bind1", "s1", "p1", Display{}); err != nil {
		t.Fatalf("Unbind: %v", err)
	}
}

func TestDeprovisionEncodesQuery(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("service_id"); got != "s 1&x" {
			t.Errorf("service_id = %q, erwartet 's 1&x' (Query muss escaped werden)", got)
		}
		w.WriteHeader(http.StatusOK)
	})
	if err := c.Deprovision(context.Background(), b, "i1", "s 1&x", "p1", Display{}); err != nil {
		t.Fatalf("Deprovision: %v", err)
	}
}

func TestRequestHonorsContextCancellation(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.GetCatalog(ctx, b); err == nil {
		t.Fatal("erwartet Fehler bei abgebrochenem Context")
	}
}

func TestInvalidJSONIsReported(t *testing.T) {
	c, b := brokerFor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`kein json`))
	})
	if _, err := c.GetCatalog(context.Background(), b); err == nil {
		t.Fatal("erwartet Fehler bei ungültigem JSON")
	}
}

func TestDisplayPlaceholders(t *testing.T) {
	d := Display{}
	if d.service() != "<service>" || d.plan() != "<plan>" || d.instance() != "<name>" {
		t.Errorf("Platzhalter fehlen: %q %q %q", d.service(), d.plan(), d.instance())
	}
	d = Display{Service: "rabbitmq", Plan: "small", Instance: "q1"}
	if d.service() != "rabbitmq" || d.plan() != "small" || d.instance() != "q1" {
		t.Errorf("Display = %+v", d)
	}
}
