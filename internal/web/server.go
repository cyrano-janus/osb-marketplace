// Package web liefert die Marketplace-UI und die JSON-API.
package web

import (
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cyrano-janus/osb-marketplace/assets"
	"github.com/cyrano-janus/osb-marketplace/internal/osbclient"
	"github.com/cyrano-janus/osb-marketplace/internal/osblog"
	"github.com/cyrano-janus/osb-marketplace/internal/registry"
)

// Server ist der Marketplace-HTTP-Server.
type Server struct {
	reg    *registry.Registry
	client *osbclient.Client
}

func NewServer(reg *registry.Registry) *Server {
	return &Server{reg: reg, client: osbclient.New()}
}

// Router baut die Gin-Routen. Templates und Static sind per go:embed eingebettet.
func (s *Server) Router() *gin.Engine {
	r := gin.New()
	r.Use(gin.Logger(), gin.Recovery())

	tmpl := template.New("root").Funcs(template.FuncMap{
		"svcColor": svcColor,
		"svcLogo":  svcLogo,
	})
	r.SetHTMLTemplate(template.Must(tmpl.ParseFS(assets.Templates(), "web/templates/*.html")))

	staticSub, err := assets.Static()
	if err != nil {
		panic(err) // embed-FS ist zur Compile-Zeit fixiert; kann nicht fehlschlagen
	}
	r.GET("/static/*filepath", func(c *gin.Context) {
		c.FileFromFS(c.Param("filepath"), http.FS(staticSub))
	})

	// UI
	r.GET("/", s.home)
	r.GET("/brokers/:id", s.brokerDetail)
	r.GET("/instances", s.instancesView)

	// API
	api := r.Group("/api")
	api.GET("/requests", s.requestLog)
	api.POST("/brokers", s.registerBroker)
	api.DELETE("/brokers/:id", s.removeBroker)
	api.POST("/brokers/:brokerID/services/:serviceID/plans/:planID/instances", s.provision)
	api.POST("/instances/:id/poll", s.pollInstance)
	api.DELETE("/instances/:id", s.deprovision)
	api.POST("/instances/:id/bindings", s.bind)
	api.DELETE("/instances/:id/bindings/:bid", s.unbind)
	api.GET("/instances/:id/bindings/:bid/credentials", s.bindingCredentials)

	return r
}

// --- UI ---

func (s *Server) home(c *gin.Context) {
	brokers := s.reg.ListBrokers()
	c.HTML(http.StatusOK, "index.html", gin.H{
		"Brokers":     brokers,
		"AllServices": unifiedServices(brokers),
	})
}

func (s *Server) brokerDetail(c *gin.Context) {
	id := c.Param("id")
	b, ok := s.reg.Broker(id)
	if !ok {
		c.String(http.StatusNotFound, "unbekannter broker")
		return
	}
	// Frischer Katalog bei jedem Aufruf; RefreshCatalog aktualisiert dabei den Cache,
	// aus dem provision später Service und Plan auflöst.
	cat, err := s.reg.RefreshCatalog(c.Request.Context(), id)
	if err != nil {
		c.HTML(http.StatusOK, "broker.html", gin.H{"Name": b.Name, "BrokerID": b.ID, "Error": err.Error()})
		return
	}
	c.HTML(http.StatusOK, "broker.html", gin.H{"Name": b.Name, "BrokerID": b.ID, "Services": cat.Services})
}

func (s *Server) instancesView(c *gin.Context) {
	insts := s.reg.ListInstances()
	views := make([]instanceView, 0, len(insts))
	for _, in := range insts {
		views = append(views, newInstanceView(in, s.reg.ListBindingsByInstance(in.ID)))
	}
	c.HTML(http.StatusOK, "instances.html", gin.H{
		"Instances": views,
		"Bindings":  s.reg.ListBindings(),
	})
}

// --- API ---

func (s *Server) requestLog(c *gin.Context) {
	c.JSON(http.StatusOK, osblog.Std().List())
}

type registerReq struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	User string `json:"user"`
	Pass string `json:"pass"`
}

func (s *Server) registerBroker(c *gin.Context) {
	var req registerReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	b, err := s.reg.RegisterBroker(c.Request.Context(), req.Name, req.URL, req.User, req.Pass)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": b.ID, "name": b.Name})
}

func (s *Server) removeBroker(c *gin.Context) {
	if err := s.reg.RemoveBroker(c.Param("id")); err != nil {
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
		return
	}
	c.Status(http.StatusNoContent)
}

type provisionReq struct {
	Name       string         `json:"name"` // Anzeigename
	Parameters map[string]any `json:"parameters"`
}

func (s *Server) provision(c *gin.Context) {
	brokerID, serviceID, planID := c.Param("brokerID"), c.Param("serviceID"), c.Param("planID")
	svc, plan, err := s.reg.FindPlan(brokerID, serviceID, planID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	broker, ok := s.reg.Broker(brokerID)
	if !ok {
		c.JSON(http.StatusGone, gin.H{"error": "broker nicht mehr registriert"})
		return
	}
	var req provisionReq
	_ = c.ShouldBindJSON(&req) // Body optional

	inst := registry.Instance{
		ID:          registry.NewID(),
		BrokerID:    brokerID,
		ServiceID:   serviceID,
		ServiceName: svc.Name,
		PlanID:      planID,
		PlanName:    plan.Name,
		Name:        req.Name,
		CreatedAt:   time.Now().UTC(),
		Params:      req.Parameters,
	}
	state, operation, err := s.client.Provision(c.Request.Context(), broker, inst.ID,
		osbclient.ProvisionRequest{ServiceID: serviceID, PlanID: planID, Parameters: req.Parameters},
		osbclient.Display{Service: svc.Name, Plan: plan.Name, Instance: inst.DisplayName()})
	if err != nil {
		replyErr(c, err)
		return
	}
	inst.State, inst.Operation = state, operation
	s.reg.PutInstance(inst)
	c.JSON(http.StatusCreated, inst)
}

func (s *Server) pollInstance(c *gin.Context) {
	inst, broker, ok := s.instanceAndBroker(c)
	if !ok {
		return
	}
	state, err := s.client.LastOperation(c.Request.Context(), broker, inst.ID, inst.Operation,
		osbclient.Display{Instance: inst.DisplayName()})
	if err != nil {
		if osbclient.StatusOf(err) == http.StatusGone {
			// 410 Gone: Instanz existiert beim Broker nicht mehr → aus der Registry werfen.
			s.reg.DeleteInstance(inst.ID)
			c.JSON(http.StatusGone, gin.H{"state": "gone"})
			return
		}
		state = "unknown"
	}
	s.reg.SetInstanceState(inst.ID, state)
	c.JSON(http.StatusOK, gin.H{"state": state})
}

func (s *Server) bind(c *gin.Context) {
	inst, broker, ok := s.instanceAndBroker(c)
	if !ok {
		return
	}
	creds, err := s.client.Bind(c.Request.Context(), broker, inst.ID, registry.NewID(),
		osbclient.BindRequest{ServiceID: inst.ServiceID, PlanID: inst.PlanID},
		osbclient.Display{Instance: inst.DisplayName()})
	if err != nil {
		replyErr(c, err)
		return
	}
	binding := registry.Binding{ID: registry.NewID(), InstanceID: inst.ID, Credentials: creds, CreatedAt: time.Now().UTC()}
	s.reg.PutBinding(binding)
	c.JSON(http.StatusCreated, binding)
}

func (s *Server) unbind(c *gin.Context) {
	inst, broker, ok := s.instanceAndBroker(c)
	if !ok {
		return
	}
	binding, ok := s.bindingOf(c, inst)
	if !ok {
		return
	}
	err := s.client.Unbind(c.Request.Context(), broker, inst.ID, binding.ID, inst.ServiceID, inst.PlanID,
		osbclient.Display{Instance: inst.DisplayName()})
	if err != nil && osbclient.StatusOf(err) != http.StatusGone {
		replyErr(c, err)
		return
	}
	s.reg.DeleteBinding(binding.ID)
	c.Status(http.StatusNoContent)
}

func (s *Server) deprovision(c *gin.Context) {
	inst, broker, ok := s.instanceAndBroker(c)
	if !ok {
		return
	}
	if n := s.reg.CountBindingsByInstance(inst.ID); n > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("%d offene bindings; erst unbind", n)})
		return
	}
	err := s.client.Deprovision(c.Request.Context(), broker, inst.ID, inst.ServiceID, inst.PlanID,
		osbclient.Display{Instance: inst.DisplayName()})
	if err != nil && osbclient.StatusOf(err) != http.StatusGone {
		replyErr(c, err)
		return
	}
	s.reg.DeleteInstance(inst.ID)
	c.JSON(http.StatusOK, gin.H{"state": "deprovisioned"})
}

func (s *Server) bindingCredentials(c *gin.Context) {
	binding, ok := s.reg.GetBinding(c.Param("bid"))
	if !ok || binding.InstanceID != c.Param("id") {
		c.JSON(http.StatusNotFound, gin.H{"error": "unbekanntes binding"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"credentials": binding.Credentials})
}

// --- Helfer ---

// instanceAndBroker löst :id zur Instanz und ihrem Broker auf und antwortet bei
// Fehlern selbst (dann ok == false).
func (s *Server) instanceAndBroker(c *gin.Context) (registry.Instance, *osbclient.Broker, bool) {
	inst, ok := s.reg.GetInstance(c.Param("id"))
	if !ok {
		c.JSON(http.StatusGone, gin.H{"error": "instanz unbekannt oder bereits gelöscht"})
		return registry.Instance{}, nil, false
	}
	broker, ok := s.reg.Broker(inst.BrokerID)
	if !ok {
		c.JSON(http.StatusGone, gin.H{"error": "broker nicht mehr registriert"})
		return registry.Instance{}, nil, false
	}
	return inst, broker, true
}

// bindingOf löst :bid auf und prüft, dass das Binding zur Instanz gehört.
func (s *Server) bindingOf(c *gin.Context, inst registry.Instance) (registry.Binding, bool) {
	binding, ok := s.reg.GetBinding(c.Param("bid"))
	if !ok || binding.InstanceID != inst.ID {
		c.JSON(http.StatusGone, gin.H{"error": "binding/instance unbekannt"})
		return registry.Binding{}, false
	}
	return binding, true
}

// replyErr spiegelt eine Broker-Fehlerantwort samt Status und Rohbody an den
// Client; alles andere (Netzwerk, Timeout, ungültiges JSON) wird zu 502.
func replyErr(c *gin.Context, err error) {
	var ae *osbclient.APIError
	if errors.As(err, &ae) {
		c.JSON(ae.Status, gin.H{"error": ae.Body})
		return
	}
	c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
}
