package guestrt

import (
	"os"
	"os/signal"
	"syscall"
)

// RunInit is the container's PID 1 (the bases binary run as "__init"): it
// reaps orphaned processes and exits on SIGTERM or SIGINT, which ends the PID
// namespace and every process in it.
func RunInit() {
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, syscall.SIGTERM, syscall.SIGINT, syscall.SIGCHLD)
	for s := range sigs {
		if s == syscall.SIGCHLD {
			for {
				var ws syscall.WaitStatus
				pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil)
				if pid <= 0 || err != nil {
					break
				}
			}
			continue
		}
		os.Exit(0)
	}
}
