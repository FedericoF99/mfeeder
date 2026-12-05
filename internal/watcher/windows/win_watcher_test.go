//go:build windows

package windows

import (
	"testing"
	"time"

	"mfeeder/internal/config"
)

func TestWatcherFlushesBeforeShutdown(t *testing.T) {
	w := &WinWatcher{Cfg: &config.Conf{}}
	ch, err := w.Watch()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if ok, _, err := postMessageW.Call(w.hwnd, WmClose, 0, 0); ok == 0 {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event, ok := <-ch:
			if !ok {
				t.Fatal("watcher stopped before final flush")
			}
			if event.Flushed != nil {
				close(event.Flushed)
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for shutdown")
		}
	}
}
