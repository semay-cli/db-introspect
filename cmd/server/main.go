package main

import (
	"log"

	dbintrospect "github.com/semay-cli/db-introspect"
)

func main() {
	service, err := dbintrospect.NewFromEnv()
	if err != nil {
		log.Fatalf("initialize db-introspect: %v", err)
	}
	defer service.Close()

	log.Println("read-only database introspection service started")
	if err := service.Listen(); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}
