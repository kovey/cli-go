package app

import (
	"bytes"
	"errors"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kovey/debug-go/debug"
)

// healthServ is a configurable service implementing the optional Ready and
// Health callbacks on top of ServBase.
type healthServ struct {
	ServBase
	initErr     error
	runErr      error
	block       bool
	started     chan struct{}
	readyFunc   func(AppInterface) error
	healthFunc  func(AppInterface) error
	readyCalls  int32
	healthCalls int32
}

func (s *healthServ) Init(AppInterface) error { return s.initErr }

func (s *healthServ) Run(a AppInterface) error {
	if s.started != nil {
		close(s.started)
	}

	if s.block {
		<-a.Context().Done()
	}

	return s.runErr
}

func (s *healthServ) AsyncLogClose(AppInterface) {}

func (s *healthServ) Ready(a AppInterface) error {
	atomic.AddInt32(&s.readyCalls, 1)
	if s.readyFunc != nil {
		return s.readyFunc(a)
	}

	return nil
}

func (s *healthServ) Health(a AppInterface) error {
	atomic.AddInt32(&s.healthCalls, 1)
	if s.healthFunc != nil {
		return s.healthFunc(a)
	}

	return nil
}

// bareServ implements ServInterface directly, without ServBase, so it does
// not provide the optional Health/Ready callbacks.
type bareServ struct{}

func (s *bareServ) Flag(AppInterface) error     { return nil }
func (s *bareServ) Init(AppInterface) error     { return nil }
func (s *bareServ) Run(AppInterface) error      { return nil }
func (s *bareServ) AsyncLog(AppInterface)       {}
func (s *bareServ) AsyncLogClose(AppInterface)  {}
func (s *bareServ) Reload(AppInterface) error   { return nil }
func (s *bareServ) Panic(AppInterface)          {}
func (s *bareServ) Usage()                      {}
func (s *bareServ) PidFile(AppInterface) string { return "" }
func (s *bareServ) Version() string             { return "0.0.0" }
func (s *bareServ) Author() string              { return "test" }

type lockedWriter struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.buf.Write(p)
}

// resetDebugSafeForTest installs a concurrency-safe debug writer because new
// lifecycle tests log from multiple goroutines.
func resetDebugSafeForTest(t *testing.T) {
	t.Helper()
	debug.SetWriter(&lockedWriter{})
	t.Cleanup(func() {
		debug.SetWriter(os.Stdout)
		debug.SetFileLine(debug.File_Line_Off)
		debug.SetLevel(debug.Debug_Info)
	})
}

func setHealthCheckForTest(t *testing.T, d *Daemon, interval time.Duration, threshold int) {
	t.Helper()
	oldInterval := d.cfg.Daemon.HealthCheckInterval
	oldThreshold := d.cfg.Daemon.HealthFailureThreshold
	d.cfg.Daemon.HealthCheckInterval = interval
	d.cfg.Daemon.HealthFailureThreshold = threshold
	t.Cleanup(func() {
		d.cfg.Daemon.HealthCheckInterval = oldInterval
		d.cfg.Daemon.HealthFailureThreshold = oldThreshold
	})
}

func waitUntil(t *testing.T, timeout time.Duration, cond func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s: %s", timeout, msg)
}

func TestServBaseHealthReadyDefaults(t *testing.T) {
	var base ServBase
	if err := base.Health(nil); err != nil {
		t.Fatalf("ServBase.Health = %v, want nil", err)
	}
	if err := base.Ready(nil); err != nil {
		t.Fatalf("ServBase.Ready = %v, want nil", err)
	}

	var serv ServInterface = &testServ{}
	if _, ok := serv.(HealthInterface); !ok {
		t.Fatal("*testServ should implement HealthInterface via ServBase")
	}
	if _, ok := serv.(ReadyInterface); !ok {
		t.Fatal("*testServ should implement ReadyInterface via ServBase")
	}

	var bare ServInterface = &bareServ{}
	if _, ok := bare.(HealthInterface); ok {
		t.Fatal("bareServ must not implement HealthInterface")
	}
	if _, ok := bare.(ReadyInterface); ok {
		t.Fatal("bareServ must not implement ReadyInterface")
	}

	iface := reflect.TypeOf((*ServInterface)(nil)).Elem()
	for i := 0; i < iface.NumMethod(); i++ {
		name := iface.Method(i).Name
		if name == "Health" || name == "Ready" {
			t.Fatalf("ServInterface must not expose %s", name)
		}
	}
}

func TestServiceStatusNilServ(t *testing.T) {
	d := NewDaemon("test-health-nil")
	st := d.ServiceStatus()
	if st.Ready || st.Healthy || st.LastReadyError != "" || st.LastHealthError != "" || !st.CheckedAt.IsZero() {
		t.Fatalf("unexpected default status: %+v", st)
	}

	if d.checkServiceCallbacks() {
		t.Fatal("nil serv must not request exit")
	}
	if st := d.ServiceStatus(); !st.CheckedAt.IsZero() {
		t.Fatalf("status changed with nil serv: %+v", st)
	}
	if d.Context().Err() != nil {
		t.Fatal("context should not be canceled with nil serv")
	}
}

func TestServiceStatusBareServNoCallbacks(t *testing.T) {
	d := NewDaemon("test-health-bare")
	d.serv = &bareServ{}
	d.healthFails = 2

	if d.checkServiceCallbacks() {
		t.Fatal("service without callbacks must not request exit")
	}
	st := d.ServiceStatus()
	if !st.Ready || !st.Healthy || st.LastReadyError != "" || st.LastHealthError != "" || st.CheckedAt.IsZero() {
		t.Fatalf("unexpected status for callback-less service: %+v", st)
	}
	if d.healthFails != 0 {
		t.Fatalf("healthFails = %d, want 0 for callback-less service", d.healthFails)
	}
}

func TestCheckReadyUpdatesStatus(t *testing.T) {
	resetDebugSafeForTest(t)
	serv := &healthServ{}
	serv.readyFunc = func(AppInterface) error { return errors.New("warming up") }
	d := NewDaemon("test-ready-status")
	d.serv = serv

	d.checkReady()
	st := d.ServiceStatus()
	if st.Ready || st.LastReadyError != "warming up" || st.CheckedAt.IsZero() {
		t.Fatalf("unexpected failed ready status: %+v", st)
	}

	serv.readyFunc = func(AppInterface) error { return nil }
	d.checkReady()
	st = d.ServiceStatus()
	if !st.Ready || st.LastReadyError != "" || st.CheckedAt.IsZero() {
		t.Fatalf("unexpected ready status: %+v", st)
	}
}

func TestReadyRetryThenSuccess(t *testing.T) {
	resetDebugSafeForTest(t)
	serv := &healthServ{block: true}
	serv.readyFunc = func(AppInterface) error {
		if atomic.LoadInt32(&serv.readyCalls) == 1 {
			return errors.New("warming up")
		}
		return nil
	}

	d := NewDaemon("test-ready-retry")
	setHealthCheckForTest(t, d, 10*time.Millisecond, 3)
	d.serv = serv
	done := make(chan error, 1)
	go func() { done <- d.runApp() }()

	waitUntil(t, 2*time.Second, func() bool {
		return d.ServiceStatus().Ready
	}, "service should become ready")

	st := d.ServiceStatus()
	if st.LastReadyError != "" || st.CheckedAt.IsZero() {
		t.Fatalf("unexpected ready status: %+v", st)
	}
	if calls := atomic.LoadInt32(&serv.readyCalls); calls < 2 {
		t.Fatalf("Ready calls = %d, want >= 2", calls)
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

func TestReadyFailureHealthSuccess(t *testing.T) {
	resetDebugSafeForTest(t)
	serv := &healthServ{}
	serv.readyFunc = func(AppInterface) error { return errors.New("not ready yet") }
	serv.healthFunc = func(AppInterface) error { return nil }
	d := NewDaemon("test-ready-fail-health-ok")
	d.serv = serv

	if d.checkServiceCallbacks() {
		t.Fatal("ready failure must not request exit")
	}
	st := d.ServiceStatus()
	if st.Ready || st.LastReadyError != "not ready yet" {
		t.Fatalf("unexpected ready fields: %+v", st)
	}
	if !st.Healthy || st.LastHealthError != "" {
		t.Fatalf("unexpected health fields: %+v", st)
	}
	if d.Context().Err() != nil {
		t.Fatal("context should not be canceled")
	}
}

func TestHealthFailureThresholdExitsRunApp(t *testing.T) {
	cases := []struct {
		name      string
		threshold int
	}{
		{name: "threshold2", threshold: 2},
		{name: "threshold1", threshold: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetDebugSafeForTest(t)
			serv := &healthServ{block: true}
			serv.healthFunc = func(AppInterface) error { return errors.New("db down") }
			d := NewDaemon("test-health-exit-" + tc.name)
			setHealthCheckForTest(t, d, 10*time.Millisecond, tc.threshold)
			d.serv = serv

			done := make(chan error, 1)
			go func() { done <- d.runApp() }()

			select {
			case err := <-done:
				if !errors.Is(err, ErrAppUnhealthy) {
					t.Fatalf("runApp error = %v, want ErrAppUnhealthy", err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("runApp did not exit after health threshold")
			}

			if d.Context().Err() == nil {
				t.Fatal("context should be canceled after unhealthy exit")
			}
			st := d.ServiceStatus()
			if st.Healthy || st.LastHealthError != "db down" || st.CheckedAt.IsZero() {
				t.Fatalf("unexpected status: %+v", st)
			}
			if calls := atomic.LoadInt32(&serv.healthCalls); int(calls) < tc.threshold {
				t.Fatalf("Health calls = %d, want >= %d", calls, tc.threshold)
			}
		})
	}
}

func TestHealthRecoveryResetsFailureCount(t *testing.T) {
	resetDebugSafeForTest(t)
	serv := &healthServ{}
	fails := 0
	serv.healthFunc = func(AppInterface) error {
		fails++
		if fails == 3 {
			return nil
		}
		return errors.New("flaky")
	}
	d := NewDaemon("test-health-reset")
	setHealthCheckForTest(t, d, time.Second, 3)
	d.serv = serv

	for i := 0; i < 2; i++ {
		if d.checkServiceCallbacks() {
			t.Fatalf("check %d should not request exit before threshold", i)
		}
	}

	if d.checkServiceCallbacks() {
		t.Fatal("healthy check should not request exit")
	}
	if st := d.ServiceStatus(); !st.Healthy || st.LastHealthError != "" {
		t.Fatalf("unexpected recovered status: %+v", st)
	}

	for i := 0; i < 2; i++ {
		if d.checkServiceCallbacks() {
			t.Fatalf("failure %d after recovery should not request exit", i)
		}
	}
	if d.Context().Err() != nil {
		t.Fatal("context canceled before threshold reached")
	}

	if !d.checkServiceCallbacks() {
		t.Fatal("third consecutive failure should request exit")
	}
	if !errors.Is(d.getChildRunErr(), ErrAppUnhealthy) {
		t.Fatalf("childRunErr = %v, want ErrAppUnhealthy", d.getChildRunErr())
	}
	if d.Context().Err() == nil {
		t.Fatal("context should be canceled at threshold")
	}
}

func TestHealthRecoveryInRunApp(t *testing.T) {
	resetDebugSafeForTest(t)
	serv := &healthServ{block: true}
	serv.healthFunc = func(AppInterface) error {
		if atomic.LoadInt32(&serv.healthCalls) <= 2 {
			return errors.New("transient")
		}
		return nil
	}
	d := NewDaemon("test-health-runapp-recover")
	setHealthCheckForTest(t, d, 10*time.Millisecond, 3)
	d.serv = serv
	done := make(chan error, 1)
	go func() { done <- d.runApp() }()

	waitUntil(t, 2*time.Second, func() bool {
		return atomic.LoadInt32(&serv.healthCalls) >= 3 && d.ServiceStatus().Healthy
	}, "health check should recover")

	if d.Context().Err() != nil {
		t.Fatal("context should stay alive after recovery")
	}
	if st := d.ServiceStatus(); st.LastHealthError != "" {
		t.Fatalf("LastHealthError should be cleared: %+v", st)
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

func TestRunServiceInitErrorSkipsReady(t *testing.T) {
	resetDebugSafeForTest(t)
	serv := &healthServ{initErr: errors.New("init boom")}
	d := NewDaemon("test-init-skip-ready")
	d.serv = serv

	err := d.runApp()
	if !errors.Is(err, ErrAppInit) {
		t.Fatalf("runApp error = %v, want ErrAppInit", err)
	}
	if calls := atomic.LoadInt32(&serv.readyCalls); calls != 0 {
		t.Fatalf("Ready calls = %d, want 0 after Init failure", calls)
	}
	if calls := atomic.LoadInt32(&serv.healthCalls); calls != 0 {
		t.Fatalf("Health calls = %d, want 0 after Init failure", calls)
	}
}

func TestServiceStatusConcurrentAccess(t *testing.T) {
	resetDebugSafeForTest(t)
	serv := &healthServ{}
	d := NewDaemon("test-status-concurrent")
	d.serv = serv

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			d.checkServiceCallbacks()
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = d.ServiceStatus()
		}
	}()
	wg.Wait()

	if st := d.ServiceStatus(); !st.Ready || !st.Healthy {
		t.Fatalf("unexpected status after concurrent checks: %+v", st)
	}
}
