//go:build unix

package appkit

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
)

func (r *tenantsReloader) listenReloadSignal() func() error {
	ch := make(chan os.Signal, 1)
	done := make(chan struct{})
	stopped := make(chan struct{})
	signal.Notify(ch, syscall.SIGHUP)
	go func() {
		defer close(stopped)
		for {
			select {
			case <-ch:
				_ = r.reload()
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() error {
		once.Do(func() {
			signal.Stop(ch)
			close(done)
			<-stopped
		})
		return nil
	}
}
