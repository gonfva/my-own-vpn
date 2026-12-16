//go:build !windows

package main

import (
	"log"
	"os"
	"os/signal"
	"syscall"
)

// registerShutdownHandlers listens for SIGINT and SIGTERM so the process
// disconnects WireGuard and cleans up cloud resources before exiting.
func registerShutdownHandlers(_, onImmediateShutdown func()) {
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	go func() {
		sig := <-sigCh
		log.Printf("[shutdown] Received signal %v - cleaning up", sig)
		onImmediateShutdown()
	}()
}
