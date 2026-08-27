package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/cyrano-janus/osb-marketplace/internal/osbclient"
	"github.com/cyrano-janus/osb-marketplace/internal/registry"
)

func TestMain(m *testing.M) {
	gin.SetMode(gin.TestMode)
	m.Run()
}

// fakeBroker liefert einen Broker, der Provision synchron bestätigt und Bind
// Credentials zurückgibt.
func fakeBroker(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v2/catalog":
			_, _ = w.Write([]byte(`{"services":[{"id":"s1","name":"rabbitmq","description":"Queues","bindable":true,
				"plans":[{"id":"p1","name":"small","description":"klein","free":true}]}]}`))
		case strings.HasSuffix(r.URL.Path, "/last_operation"):
			_, _ = w.Write([]byte(`{"state":"succeeded"}`))
		case strings.Contains(r.URL.Path, "/service_bindings/"):
			if r.Method == http.MethodDelete {
				_, _ = w.Write([]byte(`{}`))
				return
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"credentials":{"uri":"amqp://user:pw@host:5672","port":5672}}`))
		default: // Provision / Deprovision
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type testEnv struct {
	t   *testing.T
	reg *registry.Registry
	r   *gin.Engine
}

func newTestEnv(t *testing.T) *testEnv {
	reg := registry.New()
	return &testEnv{t: t, reg: reg, r: NewServer(reg).Router()}
}

func (e *testEnv) do(method, path, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	var rdr *strings.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	} else {
		rdr = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rdr)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	e.r.ServeHTTP(w, req)
	return w
}

// Rendert alle UI-Seiten mit echten Daten — fängt kaputte Template-Referenzen ab.
func TestUIPagesRender(t *testing.T) {
	e := newTestEnv(t)
	broker := fakeBroker(t)
	b, err := e.reg.RegisterBroker(context.Background(), "kind-broker", broker.URL, "", "")
	if err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}
	if w := e.do(http.MethodPost,
		"/api/brokers/"+b.ID+"/services/s1/plans/p1/instances", `{"name":"meine-queue"}`); w.Code != http.StatusCreated {
		t.Fatalf("provision = %d: %s", w.Code, w.Body)
	}

	for _, page := range []string{"/", "/brokers/" + b.ID, "/instances"} {
		w := e.do(http.MethodGet, page, "")
		if w.Code != http.StatusOK {
			t.Errorf("GET %s = %d", page, w.Code)
		}
		body := w.Body.String()
		if !strings.Contains(body, "OSB Marketplace") {
			t.Errorf("GET %s: Layout fehlt (topnav/head nicht gerendert)", page)
		}
		if !strings.Contains(body, "osb-log-panel") {
			t.Errorf("GET %s: logpanel-Partial fehlt", page)
		}
		if strings.Contains(body, "<no value>") || strings.Contains(body, "ZgotmplZ") {
			t.Errorf("GET %s: Template-Platzhalter unaufgelöst", page)
		}
	}

	home := e.do(http.MethodGet, "/", "").Body.String()
	if !strings.Contains(home, "kind-broker") || !strings.Contains(home, "rabbitmq") {
		t.Error("Startseite listet Broker/Service nicht")
	}
	insts := e.do(http.MethodGet, "/instances", "").Body.String()
	if !strings.Contains(insts, "meine-queue") {
		t.Error("Instances-Seite zeigt die Instanz nicht")
	}
}

func TestStaticAssetsServed(t *testing.T) {
	e := newTestEnv(t)
	for _, f := range []string{"/static/style.css", "/static/app.js", "/static/instances.js", "/static/logpanel.js"} {
		if w := e.do(http.MethodGet, f, ""); w.Code != http.StatusOK {
			t.Errorf("GET %s = %d", f, w.Code)
		}
	}
}

func TestLifecycleProvisionBindUnbindDeprovision(t *testing.T) {
	e := newTestEnv(t)
	broker := fakeBroker(t)
	b, err := e.reg.RegisterBroker(context.Background(), "b", broker.URL, "", "")
	if err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}

	w := e.do(http.MethodPost, "/api/brokers/"+b.ID+"/services/s1/plans/p1/instances", `{}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("provision = %d: %s", w.Code, w.Body)
	}
	var inst registry.Instance
	if err := json.Unmarshal(w.Body.Bytes(), &inst); err != nil {
		t.Fatalf("provision-Antwort: %v", err)
	}
	if inst.State != osbclient.StateSucceeded {
		t.Errorf("State = %q", inst.State)
	}

	if w := e.do(http.MethodPost, "/api/instances/"+inst.ID+"/poll", ""); w.Code != http.StatusOK {
		t.Fatalf("poll = %d: %s", w.Code, w.Body)
	}

	w = e.do(http.MethodPost, "/api/instances/"+inst.ID+"/bindings", `{}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("bind = %d: %s", w.Code, w.Body)
	}
	var binding registry.Binding
	if err := json.Unmarshal(w.Body.Bytes(), &binding); err != nil {
		t.Fatalf("bind-Antwort: %v", err)
	}

	// Deprovision muss an offenen Bindings scheitern.
	if w := e.do(http.MethodDelete, "/api/instances/"+inst.ID, ""); w.Code != http.StatusConflict {
		t.Fatalf("deprovision mit Binding = %d, erwartet 409", w.Code)
	}

	w = e.do(http.MethodGet, "/api/instances/"+inst.ID+"/bindings/"+binding.ID+"/credentials", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "amqp://") {
		t.Fatalf("credentials = %d: %s", w.Code, w.Body)
	}
	// Credentials dürfen nicht über eine fremde Instanz-ID abrufbar sein.
	if w := e.do(http.MethodGet, "/api/instances/fremd/bindings/"+binding.ID+"/credentials", ""); w.Code != http.StatusNotFound {
		t.Errorf("credentials mit falscher Instanz = %d, erwartet 404", w.Code)
	}

	if w := e.do(http.MethodDelete, "/api/instances/"+inst.ID+"/bindings/"+binding.ID, ""); w.Code != http.StatusNoContent {
		t.Fatalf("unbind = %d: %s", w.Code, w.Body)
	}
	if w := e.do(http.MethodDelete, "/api/instances/"+inst.ID, ""); w.Code != http.StatusOK {
		t.Fatalf("deprovision = %d: %s", w.Code, w.Body)
	}
	if _, ok := e.reg.GetInstance(inst.ID); ok {
		t.Error("Instanz nach Deprovision noch in der Registry")
	}
}

// 410 beim Poll muss die Instanz aus der Registry werfen (Roadmap Phase 2).
func TestPollGoneRemovesInstance(t *testing.T) {
	e := newTestEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/catalog" {
			_, _ = w.Write([]byte(`{"services":[]}`))
			return
		}
		w.WriteHeader(http.StatusGone)
	}))
	defer srv.Close()
	b, err := e.reg.RegisterBroker(context.Background(), "b", srv.URL, "", "")
	if err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}
	e.reg.PutInstance(registry.Instance{ID: "i1", BrokerID: b.ID, State: "in progress"})

	if w := e.do(http.MethodPost, "/api/instances/i1/poll", ""); w.Code != http.StatusGone {
		t.Fatalf("poll = %d, erwartet 410", w.Code)
	}
	if _, ok := e.reg.GetInstance("i1"); ok {
		t.Error("Instanz nach 410 noch in der Registry")
	}
}

func TestBrokerErrorsArePassedThrough(t *testing.T) {
	e := newTestEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/catalog" {
			_, _ = w.Write([]byte(`{"services":[{"id":"s1","name":"x","plans":[{"id":"p1","name":"p"}]}]}`))
			return
		}
		w.WriteHeader(http.StatusConflict)
		_, _ = w.Write([]byte(`{"description":"already exists"}`))
	}))
	defer srv.Close()
	b, err := e.reg.RegisterBroker(context.Background(), "b", srv.URL, "", "")
	if err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}
	w := e.do(http.MethodPost, "/api/brokers/"+b.ID+"/services/s1/plans/p1/instances", `{}`)
	if w.Code != http.StatusConflict {
		t.Fatalf("provision = %d, erwartet 409", w.Code)
	}
	if !strings.Contains(w.Body.String(), "already exists") {
		t.Errorf("Broker-Fehlertext fehlt: %s", w.Body)
	}
	if len(e.reg.ListInstances()) != 0 {
		t.Error("gescheiterte Provisionierung darf keine Instanz anlegen")
	}
}

func TestUnknownEntitiesRespondGone(t *testing.T) {
	e := newTestEnv(t)
	cases := []struct {
		method, path string
		want         int
	}{
		{http.MethodPost, "/api/instances/unbekannt/poll", http.StatusGone},
		{http.MethodPost, "/api/instances/unbekannt/bindings", http.StatusGone},
		{http.MethodDelete, "/api/instances/unbekannt", http.StatusGone},
		{http.MethodDelete, "/api/instances/unbekannt/bindings/x", http.StatusGone},
		{http.MethodGet, "/api/instances/unbekannt/bindings/x/credentials", http.StatusNotFound},
		{http.MethodGet, "/brokers/unbekannt", http.StatusNotFound},
		{http.MethodPost, "/api/brokers", http.StatusBadRequest},
	}
	for _, tc := range cases {
		if w := e.do(tc.method, tc.path, ""); w.Code != tc.want {
			t.Errorf("%s %s = %d, erwartet %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func TestRequestLogEndpoint(t *testing.T) {
	e := newTestEnv(t)
	broker := fakeBroker(t)
	if _, err := e.reg.RegisterBroker(context.Background(), "b", broker.URL, "", ""); err != nil {
		t.Fatalf("RegisterBroker: %v", err)
	}
	w := e.do(http.MethodGet, "/api/requests", "")
	if w.Code != http.StatusOK {
		t.Fatalf("requests = %d", w.Code)
	}
	var entries []struct {
		Path      string `json:"path"`
		Status    int    `json:"status"`
		CFCommand string `json:"cf_command"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &entries); err != nil {
		t.Fatalf("Log-Antwort: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("Katalog-Abruf wurde nicht protokolliert")
	}
	last := entries[len(entries)-1]
	if !strings.HasSuffix(last.Path, "/v2/catalog") || last.Status != http.StatusOK || last.CFCommand == "" {
		t.Errorf("Log-Eintrag = %+v", last)
	}
}

func TestUnifiedServicesDedupesAcrossBrokers(t *testing.T) {
	brokers := []registry.BrokerInfo{
		{
			Broker: &osbclient.Broker{ID: "b1", Name: "broker-a"},
			Services: []osbclient.Service{
				{Name: "rabbitmq", Description: "Queues", Plans: []osbclient.Plan{{ID: "p1"}, {ID: "p2"}}},
				{Name: "postgres"},
			},
		},
		{
			Broker:   &osbclient.Broker{ID: "b2", Name: "broker-b"},
			Services: []osbclient.Service{{Name: "RabbitMQ"}}, // gleicher Service, andere Schreibweise
		},
	}
	got := unifiedServices(brokers)
	if len(got) != 2 {
		t.Fatalf("Einträge = %d, erwartet 2: %+v", len(got), got)
	}
	if got[0].Name != "postgres" { // alphabetisch sortiert
		t.Errorf("Sortierung = %+v", got)
	}
	rabbit := got[1]
	if rabbit.Brokers != 2 || rabbit.Plans != 2 || rabbit.BrokerID != "b1" || rabbit.BrokerName != "broker-a" {
		t.Errorf("rabbitmq = %+v", rabbit)
	}
}

func TestSvcLogoIsCaseInsensitive(t *testing.T) {
	pg := string(svcLogo("postgresql"))
	if !strings.Contains(pg, "#336791") {
		t.Errorf("PostgreSQL-Logo = %s", pg)
	}
	if up := string(svcLogo("PostgreSQL-HA")); up != pg {
		t.Errorf("Groß-/Kleinschreibung nicht egal:\n%s\n%s", up, pg)
	}
	fallback := string(svcLogo("völlig-unbekannt"))
	if !strings.Contains(fallback, "#6B7280") {
		t.Errorf("Fallback-Farbe fehlt (muss mit # beginnen): %s", fallback)
	}
	if strings.Contains(fallback, "völ") && !strings.Contains(fallback, "völl") {
		t.Errorf("Kürzel schneidet UTF-8 kaputt: %s", fallback)
	}
}

func TestSvcColorIsStable(t *testing.T) {
	first := svcColor("rabbitmq")
	if first != svcColor("rabbitmq") {
		t.Error("svcColor ist nicht deterministisch")
	}
	if !strings.HasPrefix(first, "#") {
		t.Errorf("Farbe = %q", first)
	}
}

func TestTruncateIsRuneSafe(t *testing.T) {
	if got := truncate("übergröße", 4); got != "über" {
		t.Errorf("truncate = %q, erwartet %q", got, "über")
	}
	if got := truncate("ab", 4); got != "ab" {
		t.Errorf("truncate = %q", got)
	}
}
