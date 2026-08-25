package main

import (
	"flag"
	"log"

	"github.com/cyrano-janus/osb-marketplace/internal/registry"
	"github.com/cyrano-janus/osb-marketplace/internal/web"
)

func main() {
	addr := flag.String("addr", ":9090", "listen address")
	flag.Parse()

	reg := registry.New()
	srv := web.NewServer(reg)
	log.Printf("OSB Marketplace listening on %s", *addr)
	if err := srv.Router().Run(*addr); err != nil {
		log.Fatal(err)
	}
}
