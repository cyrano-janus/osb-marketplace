// Package web liefert die Marketplace-UI und die JSON-API.
package web

import (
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
	reg     *registry.Registry
	client  *osbclient.Client
}

func NewServer(reg *registry.Registry) *Server {
	return &Server{reg: reg, client: osbclient.New()}
}

// Router baut die Gin-Routen. Templates und Static sind per go:embed eingebettet.
func (s *Server) Router() *gin.Engine {
	r := gin.New()
	r.Use(gin.Recovery())

	tmpl := template.New("root")
	tmpl.Funcs(template.FuncMap{
		"svcColor": svcColor,
		"svcLogo":  svcLogo,
	})
	tmpl = template.Must(tmpl.ParseFS(assets.Templates(), "web/templates/*.html"))
	r.SetHTMLTemplate(tmpl)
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
	api.POST("/brokers", s.registerBroker)
	api.DELETE("/brokers/:id", s.removeBroker)
	api.POST("/brokers/:brokerID/services/:serviceID/plans/:planID/instances", s.provision)
	api.POST("/instances/:id/poll", s.pollInstance)
	api.POST("/instances/:id/bindings", s.bind)
	api.DELETE("/instances/:id/bindings/:bid", s.unbind)
	api.DELETE("/instances/:id", s.deprovision)
	api.GET("/requests", func(c *gin.Context) {
		c.JSON(http.StatusOK, osblog.Std().List())
	})
	// GET /api/instances/:id/bindings/:bid/credentials → Binding-Creds für Connect-Dialog
	api.GET("/instances/:id/bindings/:bid/credentials", func(c *gin.Context) {
		bind, ok := s.reg.GetBinding(c.Param("bid"))
		if !ok {
			c.JSON(http.StatusNotFound, gin.H{"error": "unbekanntes binding"})
			return
		}
		c.JSON(http.StatusOK, gin.H{"credentials": bind.Credentials})
	})

	return r
}

func (s *Server) home(c *gin.Context) {
	c.HTML(http.StatusOK, "index.html", gin.H{"Brokers": s.reg.ListBrokers()})
}

func (s *Server) brokerDetail(c *gin.Context) {
	id := c.Param("id")
	b, ok := s.reg.Broker(id)
	if !ok {
		c.String(http.StatusNotFound, "unbekannter broker")
		return
	}
	cat, err := s.client.GetCatalog(b)
	if err != nil {
		c.HTML(http.StatusOK, "broker.html", gin.H{"Error": err.Error(), "Name": b.Name})
		return
	}
	c.HTML(http.StatusOK, "broker.html", gin.H{"Name": b.Name, "BrokerID": b.ID, "Services": cat.Services})
}

func (s *Server) instancesView(c *gin.Context) {
	insts := s.reg.ListInstances()
	views := make([]*instanceView, 0, len(insts))
	for _, in := range insts {
		views = append(views, newInstanceView(in, s.reg.ListBindingsByInstance(in.ID)))
	}
	c.HTML(http.StatusOK, "instances.html", gin.H{
		"Instances": views,
		"Bindings":  s.reg.ListBindings(),
	})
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
	b, err := s.reg.RegisterBroker(req.Name, req.URL, req.User, req.Pass)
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
	Name       string                 `json:"name"` // Anzeigename
	Parameters map[string]interface{} `json:"parameters"`
}

func (s *Server) provision(c *gin.Context) {
	brokerID := c.Param("brokerID")
	serviceID, planID := c.Param("serviceID"), c.Param("planID")
	svc, plan, err := s.reg.FindPlan(brokerID, serviceID, planID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	var req provisionReq
	_ = c.ShouldBindJSON(&req) // Body optional
	broker, _ := s.reg.Broker(brokerID)

	inst := &registry.Instance{
		ID:          registry.NewID(),
		BrokerID:    brokerID,
		ServiceID:   serviceID,
		ServiceName: svc.Name,
		PlanID:      planID,
		PlanName:    plan.Name,
		Name:        req.Name,
		CreatedAt:   time.Now().UTC(),
		State:       "provisioning",
		Params:      req.Parameters,
	}
	state, operation, err := s.client.Provision(broker, inst.ID, osbclient.ProvisionRequest{
		ServiceID: serviceID, PlanID: planID, Parameters: req.Parameters,
	}, svc.Name, plan.Name, displayName(inst))
	if err != nil {
		if ae, ok := err.(*osbclient.APIError); ok {
			c.JSON(ae.Status, gin.H{"error": ae.Body})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	inst.Operation = operation
	inst.State = state
	s.reg.PutInstance(inst)
	c.JSON(http.StatusCreated, inst)
}

func (s *Server) pollInstance(c *gin.Context) {
	id := c.Param("id")
	inst, ok := s.reg.GetInstance(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "unbekannte instanz"})
		return
	}
	broker, ok := s.reg.Broker(inst.BrokerID)
	if !ok {
		c.JSON(http.StatusGone, gin.H{"error": "broker nicht mehr registriert"})
		return
	}
	state, err := s.client.LastOperationOp(broker, id, inst.Operation, displayName(inst))
	if err != nil {
		inst.State = "unknown"
	} else {
		inst.State = state // in progress / succeeded / failed
	}
	s.reg.PutInstance(inst)
	c.JSON(http.StatusOK, gin.H{"state": inst.State})
}

func (s *Server) bind(c *gin.Context) {
	id := c.Param("id")
	inst, ok := s.reg.GetInstance(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "unbekannte instanz"})
		return
	}
	broker, _ := s.reg.Broker(inst.BrokerID)
	creds, err := s.client.Bind(broker, id, registry.NewID(), osbclient.BindRequest{
		ServiceID: inst.ServiceID, PlanID: inst.PlanID,
	}, displayName(inst))
	if err != nil {
		if ae, ok := err.(*osbclient.APIError); ok {
			c.JSON(ae.Status, gin.H{"error": ae.Body})
			return
		}
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
		return
	}
	binding := &registry.Binding{ID: registry.NewID(), InstanceID: id, Credentials: creds, CreatedAt: time.Now().UTC()}
	s.reg.PutBinding(binding)
	c.JSON(http.StatusCreated, binding)
}

func (s *Server) unbind(c *gin.Context) {
	inst, binding, ok := s.lookupPair(c)
	if !ok {
		return
	}
	broker, _ := s.reg.Broker(inst.BrokerID)
	err := s.client.Unbind(broker, inst.ID, binding.ID, inst.ServiceID, inst.PlanID, displayName(inst))
	if err != nil && !isGone(err) {
		replyErr(c, err)
		return
	}
	s.reg.DeleteBinding(binding.ID)
	c.Status(http.StatusNoContent)
}

func (s *Server) deprovision(c *gin.Context) {
	id := c.Param("id")
	inst, ok := s.reg.GetInstance(id)
	if !ok {
		c.JSON(http.StatusGone, gin.H{"error": "instanz unbekannt oder bereits gelöscht"})
		return
	}
	if binds := s.reg.ListBindingsByInstance(id); len(binds) > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": fmt.Sprintf("%d offene bindings; erst unbind", len(binds))})
		return
	}
	broker, _ := s.reg.Broker(inst.BrokerID)
	err := s.client.Deprovision(broker, id, inst.ServiceID, inst.PlanID, displayName(inst))
	if err != nil && !isGone(err) {
		replyErr(c, err)
		return
	}
	s.reg.DeleteInstance(id)
	c.JSON(http.StatusOK, gin.H{"state": "deprovisioned"})
}

func (s *Server) lookupPair(c *gin.Context) (*registry.Instance, *registry.Binding, bool) {
	inst, iok := s.reg.GetInstance(c.Param("id"))
	bind, bok := s.reg.GetBinding(c.Param("bid"))
	if !iok || !bok || bind.InstanceID != inst.ID {
		c.JSON(http.StatusGone, gin.H{"error": "binding/instance unbekannt"})
		return nil, nil, false
	}
	return inst, bind, true
}

// displayName liefert den Anzeigenamen einer Instanz fürs CF-Log (Name oder ID).
func displayName(inst *registry.Instance) string {
	if inst.Name != "" {
		return inst.Name
	}
	return inst.ID
}

func isGone(err error) bool {
	if ae, ok := err.(*osbclient.APIError); ok {
		return ae.Status == http.StatusGone
	}
	return false
}

func replyErr(c *gin.Context, err error) {
	if ae, ok := err.(*osbclient.APIError); ok {
		c.JSON(ae.Status, gin.H{"error": ae.Body})
		return
	}
	c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})
}
