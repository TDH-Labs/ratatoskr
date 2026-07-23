package main

import (
	"fmt"
	"log"

	"github.com/tdhlabs/ratatoskr/internal/config"
	"github.com/tdhlabs/ratatoskr/internal/server"
)

func main() {
	cfg := config.Load()
	srv := server.New(cfg)

	// Two listeners: management (everything) and join-request (that one route).
	// They're split so the membership firewall can open the join port to the
	// mesh while leaving the management port scoped to members — see
	// firewall.BuildRuleSet. Either one dying is fatal: running with the join
	// listener down would silently stop new devices from being able to ask to
	// join, and running with only it up is a broken node.
	errs := make(chan error, 2)
	go func() { errs <- fmt.Errorf("management listener: %w", srv.ListenAndServe()) }()
	go func() { errs <- fmt.Errorf("join listener: %w", srv.ListenAndServeJoin()) }()
	log.Fatal(<-errs)
}
