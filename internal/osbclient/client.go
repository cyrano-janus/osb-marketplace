// Package osbclient ist ein minimaler OSB 2.17 Client für den Marketplace.
package osbclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/cyrano-janus/osb-marketplace/internal/osblog"
)

const APIVersion = "2.17"

// Broker beschreibt einen registrierten OSB-Broker.
type Broker struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"` // z.B. http://osb-broker-go.osb.svc.cluster.local
	User string `json:"user"`
	Pass string `json:"pass"`
}

// Service ist ein Eintrag aus dem Katalog eines Brokers.
type Service struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Bindable    bool     `json:"bindable"`
	Plans       []Plan   `json:"plans"`
	Tags        []string `json:"tags,omitempty"`
}

type Plan struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Free        bool           `json:"free"`
	Schemas     map[string]any `json:"schemas,omitempty"`
}

// CatalogResponse ist die Antwort auf GET /v2/catalog.
type CatalogResponse struct {
	Services []Service `json:"services"`
}

// Display sind Anzeigenamen (Service/Plan/Instanz) für das CF-Log; leere Felder
// werden durch Platzhalter wie <name> ersetzt.
type Display struct {
	Service  string
	Plan     string
	Instance string
}

func (d Display) service() string  { return orElse(d.Service, "<service>") }
func (d Display) plan() string     { return orElse(d.Plan, "<plan>") }
func (d Display) instance() string { return orElse(d.Instance, "<name>") }

func orElse(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

// APIError kapselt eine Broker-Fehlerantwort (inkl. OSB-Statuscodes wie 410 Gone).
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("broker %d: %s", e.Status, e.Body) }

// StatusOf liefert den HTTP-Status einer Broker-Fehlerantwort (0, falls err kein APIError ist).
func StatusOf(err error) int {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Status
	}
	return 0
}

// Client spricht einen Broker per OSB 2.17 an.
type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{http: &http.Client{Timeout: 30 * time.Second}}
}

// request führt einen Broker-Call aus, protokolliert ihn mit CF-CLI-Äquivalent und
// liefert den HTTP-Status. Ein Body wird nur bei 2xx nach out dekodiert; ab 400
// entsteht ein *APIError. cfCmd landet im Request-Log der UI.
func (c *Client) request(ctx context.Context, b *Broker, method, path, cfCmd string, body, out any) (int, error) {
	base := strings.TrimRight(b.URL, "/") + path
	start := time.Now()
	logEntry := func(status int, errMsg string) {
		osblog.Std().Add(osblog.Entry{
			Time: start, Method: method, Path: base,
			Status: status, Duration: time.Since(start).Milliseconds(),
			Error: errMsg, CFCommand: cfCmd,
		})
	}

	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return 0, err
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, base, rdr)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-Broker-API-Version", APIVersion)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if b.User != "" || b.Pass != "" {
		req.SetBasicAuth(b.User, b.Pass)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		logEntry(0, err.Error())
		return 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		logEntry(resp.StatusCode, err.Error())
		return resp.StatusCode, fmt.Errorf("antwort des brokers nicht lesbar: %w", err)
	}
	if resp.StatusCode >= 400 {
		logEntry(resp.StatusCode, string(data))
		return resp.StatusCode, &APIError{Status: resp.StatusCode, Body: string(data)}
	}
	logEntry(resp.StatusCode, "")
	if out != nil && len(data) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return resp.StatusCode, fmt.Errorf("antwort des brokers ist kein gültiges JSON: %w", err)
		}
	}
	return resp.StatusCode, nil
}

// GetCatalog ruft GET /v2/catalog ab (dient auch als Healthcheck bei Registrierung).
func (c *Client) GetCatalog(ctx context.Context, b *Broker) (*CatalogResponse, error) {
	var cat CatalogResponse
	if _, err := c.request(ctx, b, http.MethodGet, "/v2/catalog", "cf service-brokers", nil, &cat); err != nil {
		return nil, err
	}
	return &cat, nil
}

// ProvisionRequest ist der Body von PUT /v2/service_instances/:id.
type ProvisionRequest struct {
	ServiceID  string         `json:"service_id"`
	PlanID     string         `json:"plan_id"`
	Context    map[string]any `json:"context,omitempty"`
	Parameters map[string]any `json:"parameters,omitempty"`
}

// Instance-States wie sie last_operation liefert bzw. die UI erwartet.
const (
	StateInProgress = "in progress"
	StateSucceeded  = "succeeded"
	StateFailed     = "failed"
)

// Provision legt eine Service-Instanz an. Sendet accepts_incomplete=true und
// unterscheidet 200/201 (synchron fertig) von 202 (async, operation-Token im Body).
func (c *Client) Provision(ctx context.Context, b *Broker, instanceID string, req ProvisionRequest, d Display) (state, operation string, err error) {
	cf := fmt.Sprintf("cf create-service %s %s %s", d.service(), d.plan(), d.instance())
	var out struct {
		Operation string `json:"operation"`
	}
	path := "/v2/service_instances/" + url.PathEscape(instanceID) + "?accepts_incomplete=true"
	status, err := c.request(ctx, b, http.MethodPut, path, cf, req, &out)
	if err != nil {
		return "", "", err
	}
	if status == http.StatusAccepted {
		return StateInProgress, out.Operation, nil
	}
	return StateSucceeded, out.Operation, nil
}

// LastOperation fragt GET /v2/service_instances/:id/last_operation ab und liefert
// "in progress", "succeeded" oder "failed". operation ist das Token aus einer
// 202-Antwort (leer bei synchroner Erstellung).
func (c *Client) LastOperation(ctx context.Context, b *Broker, instanceID, operation string, d Display) (string, error) {
	cf := "cf service " + d.instance() + "  # polling"
	var out struct {
		State       string `json:"state"`
		Description string `json:"description,omitempty"`
	}
	path := "/v2/service_instances/" + url.PathEscape(instanceID) + "/last_operation"
	if operation != "" {
		path += "?operation=" + url.QueryEscape(operation)
	}
	if _, err := c.request(ctx, b, http.MethodGet, path, cf, nil, &out); err != nil {
		return "", err
	}
	return out.State, nil
}

// BindRequest ist der Body von PUT /v2/service_instances/:id/service_bindings/:bid.
type BindRequest struct {
	ServiceID    string         `json:"service_id"`
	PlanID       string         `json:"plan_id"`
	BindResource map[string]any `json:"bind_resource,omitempty"`
	Parameters   map[string]any `json:"parameters,omitempty"`
}

// Bind erzeugt ein Binding und liefert die Credentials zurück.
func (c *Client) Bind(ctx context.Context, b *Broker, instanceID, bindingID string, req BindRequest, d Display) (map[string]any, error) {
	cf := "cf bind-service <app> " + d.instance()
	var out struct {
		Credentials map[string]any `json:"credentials"`
	}
	if _, err := c.request(ctx, b, http.MethodPut, bindingPath(instanceID, bindingID, nil), cf, req, &out); err != nil {
		return nil, err
	}
	return out.Credentials, nil
}

// Unbind löscht ein Binding.
func (c *Client) Unbind(ctx context.Context, b *Broker, instanceID, bindingID, serviceID, planID string, d Display) error {
	cf := "cf unbind-service <app> " + d.instance()
	q := url.Values{"service_id": {serviceID}, "plan_id": {planID}}
	_, err := c.request(ctx, b, http.MethodDelete, bindingPath(instanceID, bindingID, q), cf, nil, nil)
	return err
}

// Deprovision löscht eine Service-Instanz.
func (c *Client) Deprovision(ctx context.Context, b *Broker, instanceID, serviceID, planID string, d Display) error {
	cf := "cf delete-service " + d.instance() + " -f"
	q := url.Values{"service_id": {serviceID}, "plan_id": {planID}}
	path := "/v2/service_instances/" + url.PathEscape(instanceID) + "?" + q.Encode()
	_, err := c.request(ctx, b, http.MethodDelete, path, cf, nil, nil)
	return err
}

func bindingPath(instanceID, bindingID string, q url.Values) string {
	path := "/v2/service_instances/" + url.PathEscape(instanceID) + "/service_bindings/" + url.PathEscape(bindingID)
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}
