//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
)

// watchResize delivers SIGWINCH so the guest PTY follows local window
// resizes during the sign-in session.
func watchResize() <-chan os.Signal {
	resizes := make(chan os.Signal, 1)
	signal.Notify(resizes, syscall.SIGWINCH)
	return resizes
}
