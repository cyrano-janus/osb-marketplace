// Package osbclient ist ein minimaler OSB 2.17 Client für den Marketplace.
package osbclient

import (
	"bytes"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Bindable    bool   `json:"bindable"`
	Plans       []Plan `json:"plans"`
	Tags        []string
}

type Plan struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	Free        bool                   `json:"free"`
	Schemas     map[string]interface{} `json:"schemas,omitempty"`
}

// CatalogResponse ist die Antwort auf GET /v2/catalog.
type CatalogResponse struct {
	Services []Service `json:"services"`
}

// Client spricht einen Broker per OSB 2.17 an.
type Client struct {
	http *http.Client
}

func New() *Client {
	return &Client{http: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) do(b *Broker, method, path string, body, out interface{}) error {
	return c.doCF(b, method, path, "", body, out)
}

// doCF wie do, mit CF-CLI-Äquivalent fürs Request-Log.
func (c *Client) doCF(b *Broker, method, path, cfCmd string, body, out interface{}) error {
	start := time.Now()
	logEntry := func(status int, errMsg string) {
		osblog.Std().Add(osblog.Entry{
			Time: start, Method: method,
			Path:  strings.TrimRight(b.URL, "/") + path,
			Status: status, Duration: time.Since(start).Milliseconds(), Error: errMsg,
			CFCommand: cfCmd,
		})
	}
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequest(method, strings.TrimRight(b.URL, "/")+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("X-Broker-API-Version", APIVersion)
	req.Header.Set("Content-Type", "application/json")
	if b.User != "" || b.Pass != "" {
		token := base64.StdEncoding.EncodeToString([]byte(b.User + ":" + b.Pass))
		req.Header.Set("Authorization", "Basic "+token)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		logEntry(0, err.Error())
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		logEntry(resp.StatusCode, string(data))
		return &APIError{Status: resp.StatusCode, Body: string(data)}
	}
	logEntry(resp.StatusCode, "")
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

// APIError kapselt eine Broker-Fehlerantwort (inkl. OSB-Statuscodes wie 410 Gone).
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("broker %d: %s", e.Status, e.Body) }

// GetCatalog ruft GET /v2/catalog ab (dient auch als Healthcheck bei Registrierung).
func (c *Client) GetCatalog(b *Broker) (*CatalogResponse, error) {
	var cat CatalogResponse
	if err := c.do(b, "GET", "/v2/catalog", nil, &cat); err != nil {
		return nil, err
	}
	return &cat, nil
}

// ProvisionRequest ist der Body von PUT /v2/service_instances/:id.
type ProvisionRequest struct {
	ServiceID  string                 `json:"service_id"`
	PlanID     string                 `json:"plan_id"`
	Context    map[string]interface{} `json:"context,omitempty"`
	Parameters map[string]interface{} `json:"parameters,omitempty"`
}

// Provision legt eine Service-Instanz an (PUT, idempotent).
func (c *Client) Provision(b *Broker, instanceID string, req ProvisionRequest) error {
	return c.doCF(b, "PUT", "/v2/service_instances/"+instanceID+"?accepts_incomplete=false",
		"cf create-service <service> <plan> <name>", req, nil)
}

// LastOperation fragt GET /v2/service_instances/:id/last_operation ab.
// Gibt "in progress", "succeeded" oder "failed" zurück.
func (c *Client) LastOperation(b *Broker, instanceID string) (string, error) {
	var out struct {
		State       string `json:"state"`
		Description string `json:"description,omitempty"`
	}
	if err := c.doCF(b, "GET", "/v2/service_instances/"+instanceID+"/last_operation",
		"cf service <name>  # polling", nil, &out); err != nil {
		return "", err
	}
	return out.State, nil
}

// BindRequest ist der Body von PUT /v2/service_instances/:id/service_bindings/:bid.
type BindRequest struct {
	ServiceID  string                 `json:"service_id"`
	PlanID     string                 `json:"plan_id"`
	AppGUID    string                 `json:"bind_resource,omitempty"`
	Parameters map[string]interface{} `json:"parameters,omitempty"`
}

// Bind erzeugt ein Binding und liefert Credentials zurück.
func (c *Client) Bind(b *Broker, instanceID, bindingID string, req BindRequest) (map[string]interface{}, error) {
	var out struct {
		Credentials map[string]interface{} `json:"credentials"`
	}
	path := fmt.Sprintf("/v2/service_instances/%s/service_bindings/%s", instanceID, bindingID)
	if err := c.doCF(b, "PUT", path, "cf bind-service <app> <name>", req, &out); err != nil {
		return nil, err
	}
	return out.Credentials, nil
}

// Unbind löscht ein Binding.
func (c *Client) Unbind(b *Broker, instanceID, bindingID, serviceID, planID string) error {
	path := fmt.Sprintf("/v2/service_instances/%s/service_bindings/%s?service_id=%s&plan_id=%s",
		instanceID, bindingID, serviceID, planID)
	return c.doCF(b, "DELETE", path, "cf unbind-service <app> <name>", nil, nil)
}

// Deprovision löscht eine Service-Instanz.
func (c *Client) Deprovision(b *Broker, instanceID, serviceID, planID string) error {
	path := fmt.Sprintf("/v2/service_instances/%s?service_id=%s&plan_id=%s",
		instanceID, serviceID, planID)
	err := c.doCF(b, "DELETE", path, "cf delete-service <name> -f", nil, nil)
	return err
}

// ConstantTimeCompare wird für Auth-Vergleiche im Marketplace selbst genutzt.
func ConstantTimeCompare(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
