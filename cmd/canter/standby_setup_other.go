//go:build !unix

package main

import "os"

// watchResize has no SIGWINCH equivalent off unix; a nil channel simply
// never fires.
func watchResize() <-chan os.Signal {
	return nil
}
