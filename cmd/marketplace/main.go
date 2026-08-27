// Command marketplace startet die OSB-Marketplace-Web-UI.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/cyrano-janus/osb-marketplace/internal/registry"
	"github.com/cyrano-janus/osb-marketplace/internal/web"
)

func main() {
	addr := flag.String("addr", ":9090", "listen address")
	debug := flag.Bool("debug", false, "Gin-Debug-Modus (ausführliches Routing-Log)")
	flag.Parse()

	if !*debug {
		gin.SetMode(gin.ReleaseMode)
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           web.NewServer(registry.New()).Router(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	// SIGINT/SIGTERM: laufende Broker-Calls noch zu Ende bringen.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("OSB Marketplace listening on %s", *addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	stop()
	log.Print("Shutdown …")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("Shutdown unvollständig: %v", err)
	}
}
