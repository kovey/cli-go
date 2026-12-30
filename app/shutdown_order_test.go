package app

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (e *eventLog) add(name string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.events = append(e.events, name)
}

func (e *eventLog) snapshot() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	res := make([]string, len(e.events))
	copy(res, e.events)
	return res
}

func (e *eventLog) index(name string) int {
	for i, v := range e.snapshot() {
		if v == name {
			return i
		}
	}
	return -1
}

type orderServ struct {
	*testServ
	events       *eventLog
	started      chan struct{}
	childStarted chan struct{}
	runErr       error
	panicRun     bool
	childDelay   time.Duration
}

func (s *orderServ) Run(a AppInterface) error {
	if s.childStarted == nil {
		s.childStarted = make(chan struct{})
	}
	a.RunChild(func(ai AppInterface) {
		close(s.childStarted)
		<-ai.Context().Done()
		if s.childDelay > 0 {
			time.Sleep(s.childDelay)
		}
		s.events.add("child-done")
	})
	<-s.childStarted
	if s.started != nil {
		close(s.started)
	}
	<-a.Context().Done()
	s.events.add("run-return")
	if s.panicRun {
		panic("run panic")
	}
	return s.runErr
}

func (s *orderServ) AsyncLog(AppInterface) {}

func (s *orderServ) AsyncLogClose(AppInterface) {
	s.events.add("log-close")
}

func (s *orderServ) Panic(AppInterface) {
	s.events.add("panic-handler")
}

func newOrderApp(name string, serv *orderServ, shutdown time.Duration, logger Logger, out *bytes.Buffer) *App {
	cfg := DefaultConfig()
	cfg.Daemon.ShutdownTimeout = shutdown
	app := New(name, WithConfig(cfg), WithLogger(logger), WithOutput(out))
	app.serv = serv
	return app
}

func TestShutdownOrderChildBeforeLogClose(t *testing.T) {
	events := &eventLog{}
	serv := &orderServ{
		testServ:   &testServ{},
		events:     events,
		started:    make(chan struct{}),
		childDelay: 30 * time.Millisecond,
	}
	app := newOrderApp("shutdown-order", serv, 2*time.Second, &captureLogger{}, &bytes.Buffer{})

	done := make(chan error, 1)
	go func() { done <- app.runApp() }()
	select {
	case <-serv.started:
	case <-time.After(2 * time.Second):
		t.Fatal("service did not start")
	}

	app.term()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runApp error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runApp did not finish")
	}

	childIdx := events.index("child-done")
	logIdx := events.index("log-close")
	runIdx := events.index("run-return")
	if childIdx < 0 || logIdx < 0 || runIdx < 0 {
		t.Fatalf("missing shutdown events: %v", events.snapshot())
	}
	if childIdx > logIdx {
		t.Fatalf("child did not finish before log close: %v", events.snapshot())
	}
	if runIdx > logIdx {
		t.Fatalf("log closed before service run returned: %v", events.snapshot())
	}
}

func TestShutdownOrderPanicStillWaitsChildThenClosesLog(t *testing.T) {
	events := &eventLog{}
	serv := &orderServ{
		testServ:   &testServ{},
		events:     events,
		started:    make(chan struct{}),
		panicRun:   true,
		childDelay: 20 * time.Millisecond,
	}
	app := newOrderApp("shutdown-panic", serv, 2*time.Second, &captureLogger{}, &bytes.Buffer{})

	done := make(chan error, 1)
	go func() { done <- app.runApp() }()
	select {
	case <-serv.started:
	case <-time.After(2 * time.Second):
		t.Fatal("service did not start")
	}

	app.term()
	select {
	case err := <-done:
		if !errors.Is(err, Err_App_Run) {
			t.Fatalf("runApp error = %v, want Err_App_Run", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runApp did not finish after panic")
	}

	if events.index("panic-handler") < 0 {
		t.Fatalf("panic handler not invoked: %v", events.snapshot())
	}
	childIdx := events.index("child-done")
	logIdx := events.index("log-close")
	if childIdx < 0 || logIdx < 0 || childIdx > logIdx {
		t.Fatalf("panic shutdown order wrong: %v", events.snapshot())
	}
}

type noopLogCloseServ struct {
	*testServ
	closed atomic.Bool
}

func (s *noopLogCloseServ) AsyncLogClose(AppInterface) {
	s.closed.Store(true)
}

func TestShutdownServiceTimeoutDoesNotBlock(t *testing.T) {
	log := &captureLogger{}
	serv := &noopLogCloseServ{testServ: &testServ{}}
	cfg := DefaultConfig()
	cfg.Daemon.ShutdownTimeout = 20 * time.Millisecond
	app := New("shutdown-timeout", WithConfig(cfg), WithLogger(log), WithOutput(&bytes.Buffer{}))
	app.serv = serv

	app.childWG.Add(1)
	start := time.Now()
	app.shutdownService()
	elapsed := time.Since(start)
	if elapsed > 500*time.Millisecond {
		t.Fatalf("shutdownService blocked for %s", elapsed)
	}
	if !serv.closed.Load() {
		t.Fatal("AsyncLogClose should still run after child timeout")
	}
	if !log.contains("timeout") {
		t.Fatalf("timeout warning not logged: %v", log.entries)
	}
	app.childWG.Done()
}

func TestRunChildTrackedByChildWG(t *testing.T) {
	app := NewDaemon("runchild-tracked")
	started := make(chan struct{})
	done := make(chan struct{})
	app.RunChild(func(a AppInterface) {
		close(started)
		<-a.Context().Done()
		close(done)
	})

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("RunChild did not start")
	}
	app.term()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunChild did not observe cancel")
	}
	if !waitGroupWithTimeout(&app.childWG, 2*time.Second) {
		t.Fatal("childWG not released after RunChild exit")
	}
	if !waitGroupWithTimeout(&app.wait, 2*time.Second) {
		t.Fatal("wait group not released after RunChild exit")
	}
}

func TestRunServiceErrorShutdownOrder(t *testing.T) {
	events := &eventLog{}
	serv := &orderServ{
		testServ: &testServ{},
		events:   events,
		started:  make(chan struct{}),
		runErr:   errors.New("run failed"),
	}
	app := newOrderApp("shutdown-runerr", serv, 2*time.Second, &captureLogger{}, &bytes.Buffer{})
	serv.panicRun = false

	done := make(chan error, 1)
	go func() { done <- app.runApp() }()
	select {
	case <-serv.started:
	case <-time.After(2 * time.Second):
		t.Fatal("service did not start")
	}
	app.term()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(fmt.Sprint(err), "run failed") {
			t.Fatalf("runApp error = %v, want run failed", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("runApp did not finish")
	}
	if events.index("child-done") > events.index("log-close") {
		t.Fatalf("error shutdown order wrong: %v", events.snapshot())
	}
}
