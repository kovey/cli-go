package app

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func setParentWatchForTest(t *testing.T, interval time.Duration, fn func() int) {
	t.Helper()
	oldInterval := workerParentPollInterval
	oldParent := getParentPid
	workerParentPollInterval = interval
	getParentPid = fn
	t.Cleanup(func() {
		workerParentPollInterval = oldInterval
		getParentPid = oldParent
	})
}

func TestWatchParentDetectsParentChange(t *testing.T) {
	resetDebugSafeForTest(t)
	var calls int32
	setParentWatchForTest(t, 5*time.Millisecond, func() int {
		if atomic.AddInt32(&calls, 1) == 1 {
			return 1000
		}
		return 2000
	})

	d := NewDaemon("test-parent-change")
	d.isBackground = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.watchParent()
	}()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watchParent did not exit after parent change")
	}

	if !errors.Is(d.getChildRunErr(), Err_App_Parent_Exited) {
		t.Fatalf("childRunErr = %v, want Err_App_Parent_Exited", d.getChildRunErr())
	}
	if d.Context().Err() == nil {
		t.Fatal("context should be canceled after parent change")
	}
}

func TestWatchParentStableUntilCancel(t *testing.T) {
	resetDebugSafeForTest(t)
	var calls int32
	setParentWatchForTest(t, 5*time.Millisecond, func() int {
		atomic.AddInt32(&calls, 1)
		return 1000
	})

	d := NewDaemon("test-parent-stable")
	d.isBackground = true
	done := make(chan struct{})
	go func() {
		defer close(done)
		d.watchParent()
	}()

	waitUntil(t, 2*time.Second, func() bool {
		return atomic.LoadInt32(&calls) >= 3
	}, "watchParent should poll repeatedly")

	if d.Context().Err() != nil {
		t.Fatal("context canceled without parent change")
	}
	if err := d.getChildRunErr(); err != nil {
		t.Fatalf("childRunErr = %v, want nil", err)
	}

	d.term()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("watchParent did not stop after cancel")
	}
	if err := d.getChildRunErr(); err != nil {
		t.Fatalf("childRunErr changed on cancel: %v", err)
	}
}

func TestWatchParentDisabledCases(t *testing.T) {
	t.Run("foreground", func(t *testing.T) {
		var calls int32
		setParentWatchForTest(t, 5*time.Millisecond, func() int {
			atomic.AddInt32(&calls, 1)
			return 111
		})
		d := NewDaemon("test-parent-fg")
		d.isBackground = false
		d.watchParent()
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatalf("foreground watchParent called getParentPid %d times", calls)
		}
		if d.Context().Err() != nil {
			t.Fatal("foreground context should not be canceled")
		}
	})

	t.Run("non-positive-parent", func(t *testing.T) {
		var calls int32
		setParentWatchForTest(t, 5*time.Millisecond, func() int {
			atomic.AddInt32(&calls, 1)
			return 0
		})
		d := NewDaemon("test-parent-zero")
		d.isBackground = true
		d.watchParent()
		if atomic.LoadInt32(&calls) > 2 {
			t.Fatalf("watchParent kept polling with invalid parent pid: %d calls", calls)
		}
		if d.Context().Err() != nil {
			t.Fatal("context should not be canceled for invalid parent pid")
		}
		if err := d.getChildRunErr(); err != nil {
			t.Fatalf("childRunErr = %v, want nil", err)
		}
	})

	t.Run("nil-context", func(t *testing.T) {
		var calls int32
		setParentWatchForTest(t, 5*time.Millisecond, func() int {
			atomic.AddInt32(&calls, 1)
			return 111
		})
		d := &Daemon{name: "test-parent-nilctx", isBackground: true}
		d.watchParent()
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatalf("watchParent with nil context called getParentPid %d times", calls)
		}
	})
}

func TestRunAppBackgroundParentExits(t *testing.T) {
	resetDebugSafeForTest(t)
	var calls int32
	setParentWatchForTest(t, 5*time.Millisecond, func() int {
		if atomic.AddInt32(&calls, 1) == 1 {
			return 100
		}
		return 200
	})

	serv := &healthServ{block: true}
	d := NewDaemon("test-parent-runapp-bg")
	d.serv = serv
	d.isBackground = true

	done := make(chan error, 1)
	go func() { done <- d.runApp() }()

	select {
	case err := <-done:
		if !errors.Is(err, Err_App_Parent_Exited) {
			t.Fatalf("runApp error = %v, want Err_App_Parent_Exited", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runApp did not exit after parent change")
	}
}

func TestRunAppForegroundSkipsParentWatch(t *testing.T) {
	resetDebugSafeForTest(t)
	var calls int32
	setParentWatchForTest(t, 5*time.Millisecond, func() int {
		atomic.AddInt32(&calls, 1)
		return 100
	})

	serv := &healthServ{block: true, started: make(chan struct{})}
	d := NewDaemon("test-parent-runapp-fg")
	d.serv = serv
	d.isBackground = false

	done := make(chan error, 1)
	go func() { done <- d.runApp() }()

	select {
	case <-serv.started:
	case <-time.After(2 * time.Second):
		t.Fatal("service did not start")
	}

	time.Sleep(30 * time.Millisecond)
	if atomic.LoadInt32(&calls) != 0 {
		t.Fatalf("foreground runApp started parent watch: %d calls", calls)
	}
	if d.Context().Err() != nil {
		t.Fatal("foreground context should stay alive")
	}

	d.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runApp error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runApp did not return after cancel")
	}
}
