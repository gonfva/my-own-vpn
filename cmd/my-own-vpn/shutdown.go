package main

import (
	"context"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gonfva/my-own-vpn/internal/app"
)

// shutdownTimeout bounds how long graceful shutdown waits for WireGuard
// disconnect and cloud resource deprovisioning before exiting.
const shutdownTimeout = 2 * time.Minute

// shutdownController is the subset of *app.Controller needed during shutdown.
type shutdownController interface {
	State() app.State
	IsActive() bool
	Shutdown(ctx context.Context) error
}

// shutdownCoordinator serializes quit confirmation prompts and ensures
// WireGuard disconnect + cloud resource cleanup runs at most once.
type shutdownCoordinator struct {
	ctrl    shutdownController
	confirm func(title, message string) bool
	quitApp func()
	timeout time.Duration

	prompting    atomic.Bool
	shuttingDown atomic.Bool
	shutdownOnce sync.Once
}

func newShutdownCoordinator(
	ctrl shutdownController,
	confirm func(title, message string) bool,
	quitApp func(),
) *shutdownCoordinator {
	return &shutdownCoordinator{
		ctrl:    ctrl,
		confirm: confirm,
		quitApp: quitApp,
		timeout: shutdownTimeout,
	}
}

// quitConfirmMessage returns a confirmation prompt tailored to the current VPN state.
func quitConfirmMessage(state app.State) string {
	switch state {
	case app.StateProvisioning, app.StateConnecting, app.StateConnected:
		return "A VPN connection is currently active. Quitting will disconnect WireGuard and clean up cloud resources.\n\nAre you sure you want to quit?"
	case app.StateDisconnecting, app.StateDeprovisioning, app.StateError:
		return "Disconnecting and cleaning up cloud resources is currently in progress. Wait for cleanup to finish and quit?"
	default:
		return "Are you sure you want to quit My Own VPN?"
	}
}

// RequestQuit asks the user for confirmation (when askConfirm is true) and,
// if confirmed, disconnects WireGuard, cleans up cloud resources, and quits.
func (s *shutdownCoordinator) RequestQuit(askConfirm bool) {
	if s.shuttingDown.Load() {
		return
	}

	if askConfirm && s.confirm != nil {
		if !s.prompting.CompareAndSwap(false, true) {
			return
		}
		state := app.StateDisconnected
		if s.ctrl != nil {
			state = s.ctrl.State()
		}
		confirmed := s.confirm("Quit My Own VPN", quitConfirmMessage(state))
		s.prompting.Store(false)
		if !confirmed {
			fmt.Println("Quit cancelled by user")
			return
		}
	}

	s.ShutdownNow()
}

// ShutdownNow immediately disconnects WireGuard, cleans up cloud resources,
// and quits the application. Safe to call concurrently or multiple times;
// subsequent callers block until the first shutdown completes.
func (s *shutdownCoordinator) ShutdownNow() {
	s.shuttingDown.Store(true)
	s.shutdownOnce.Do(func() {
		if s.ctrl != nil && s.ctrl.IsActive() {
			fmt.Println("Shutting down: disconnecting WireGuard and cleaning up cloud resources...")
			timeout := s.timeout
			if timeout <= 0 {
				timeout = shutdownTimeout
			}
			ctx, cancel := context.WithTimeout(context.Background(), timeout)
			defer cancel()

			if err := s.ctrl.Shutdown(ctx); err != nil {
				log.Printf("[shutdown] Cleanup finished with error: %v", err)
			} else {
				fmt.Println("Cleanup completed successfully")
			}
		} else {
			fmt.Println("Shutting down")
		}

		if s.quitApp != nil {
			s.quitApp()
		}
	})
}
