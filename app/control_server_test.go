package app

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func collectControlMessages(t *testing.T, ch <-chan controlMessage, count int, timeout time.Duration) []controlMessage {
	t.Helper()
	out := make([]controlMessage, 0, count)
	deadline := time.After(timeout)
	for len(out) < count {
		select {
		case msg := <-ch:
			out = append(out, msg)
		case <-deadline:
			t.Fatalf("received %d/%d control messages: %+v", len(out), count, out)
		}
	}
	return out
}

func TestControlServerMessageFlow(t *testing.T) {
	log := &captureLogger{}
	msgCh := make(chan controlMessage, 32)
	srv, err := startControlServer(msgCh, log)
	if err != nil {
		t.Fatalf("startControlServer error: %v", err)
	}
	t.Cleanup(srv.Close)

	dirInfo, err := os.Stat(srv.Dir())
	if err != nil {
		t.Fatalf("stat control dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("control dir mode = %o, want 700", perm)
	}
	sockInfo, err := os.Stat(srv.Path())
	if err != nil {
		t.Fatalf("stat control socket: %v", err)
	}
	if perm := sockInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("control socket mode = %o, want 600", perm)
	}

	conn, err := net.Dial("unix", srv.Path())
	if err != nil {
		t.Fatalf("dial control socket: %v", err)
	}
	enc := json.NewEncoder(conn)
	if err := enc.Encode(controlMessage{Type: controlTypeHello, Pid: 111}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Encode(controlMessage{
		Type:        controlTypeStatus,
		Pid:         111,
		Ready:       true,
		Healthy:     true,
		HealthError: "ok",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("not json\n\n")); err != nil {
		t.Fatal(err)
	}
	if err := enc.Encode(controlMessage{Type: controlTypeHeartbeat, Pid: 111}); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()

	msgs := collectControlMessages(t, msgCh, 3, 2*time.Second)
	if msgs[0].Type != controlTypeHello || msgs[0].Pid != 111 {
		t.Fatalf("first message mismatch: %+v", msgs[0])
	}
	if msgs[1].Type != controlTypeStatus || !msgs[1].Ready || !msgs[1].Healthy || msgs[1].HealthError != "ok" {
		t.Fatalf("status message mismatch: %+v", msgs[1])
	}
	if msgs[2].Type != controlTypeHeartbeat || msgs[2].Pid != 111 {
		t.Fatalf("heartbeat message mismatch: %+v", msgs[2])
	}
	if !log.contains("control message decode error") {
		t.Fatalf("invalid JSON line was not logged: %v", log.entries)
	}

	srv.Close()
	if _, err := os.Stat(srv.Dir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("control dir not removed after Close: %v", err)
	}
}

func TestControlServerCloseActiveConnAndError(t *testing.T) {
	srv, err := startControlServer(make(chan controlMessage, 8), &captureLogger{})
	if err != nil {
		t.Fatalf("startControlServer error: %v", err)
	}

	conn, err := net.Dial("unix", srv.Path())
	if err != nil {
		t.Fatalf("dial control socket: %v", err)
	}

	closed := make(chan struct{})
	go func() {
		srv.Close()
		close(closed)
	}()

	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("control server Close blocked on active connection")
	}
	_ = conn.Close()
	if _, err := os.Stat(srv.Dir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("control dir not removed after Close: %v", err)
	}

	t.Setenv("TMPDIR", filepath.Join(t.TempDir(), "missing", "dir"))
	if _, err := startControlServer(make(chan controlMessage, 1), nil); err == nil {
		t.Fatal("startControlServer should fail when temp dir is unavailable")
	}
}

func TestControlClientSendAndClose(t *testing.T) {
	msgCh := make(chan controlMessage, 8)
	srv, err := startControlServer(msgCh, &captureLogger{})
	if err != nil {
		t.Fatalf("startControlServer error: %v", err)
	}
	t.Cleanup(srv.Close)

	conn, err := net.Dial("unix", srv.Path())
	if err != nil {
		t.Fatalf("dial control socket: %v", err)
	}
	client := &controlClient{conn: conn}
	if err := client.send(controlMessage{Type: controlTypeHello, Pid: 7}); err != nil {
		t.Fatalf("client send error: %v", err)
	}
	msgs := collectControlMessages(t, msgCh, 1, 2*time.Second)
	if msgs[0].Type != controlTypeHello || msgs[0].Pid != 7 {
		t.Fatalf("server message mismatch: %+v", msgs[0])
	}

	client.Close()
	client.Close()
	if err := client.send(controlMessage{Type: controlTypeHeartbeat, Pid: 7}); !errors.Is(err, errControlClosed) {
		t.Fatalf("send after Close err = %v, want errControlClosed", err)
	}
}
