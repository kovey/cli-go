package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
)

const controlScannerMaxToken = 64 * 1024

// controlServer accepts local unix socket connections from the daemon worker
// and forwards decoded control messages to msgCh.
type controlServer struct {
	dir       string
	path      string
	ln        net.Listener
	msgCh     chan<- controlMessage
	logger    Logger
	done      chan struct{}
	wg        sync.WaitGroup
	mu        sync.Mutex
	conns     map[net.Conn]struct{}
	closed    bool
	closeOnce sync.Once
}

func startControlServer(msgCh chan<- controlMessage, logger Logger) (*controlServer, error) {
	if logger == nil {
		logger = defaultLogger
	}

	dir, err := os.MkdirTemp("", "cli-go-ctl-")
	if err != nil {
		return nil, err
	}

	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}

	path := filepath.Join(dir, "ctl.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}

	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}

	s := &controlServer{
		dir:    dir,
		path:   path,
		ln:     ln,
		msgCh:  msgCh,
		logger: logger,
		done:   make(chan struct{}),
		conns:  make(map[net.Conn]struct{}),
	}
	s.wg.Add(1)
	go s.serve()
	return s, nil
}

func (s *controlServer) Path() string {
	return s.path
}

func (s *controlServer) Dir() string {
	return s.dir
}

func (s *controlServer) serve() {
	defer s.wg.Done()
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.done:
				return
			default:
			}
			if !errors.Is(err, net.ErrClosed) {
				s.logger.Warn("control server accept error: %s", err)
			}
			return
		}

		if !s.trackConn(conn) {
			continue
		}
		s.wg.Add(1)
		go s.readConn(conn)
	}
}

func (s *controlServer) trackConn(conn net.Conn) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		_ = conn.Close()
		return false
	}

	s.conns[conn] = struct{}{}
	return true
}

func (s *controlServer) untrackConn(conn net.Conn) {
	s.mu.Lock()
	delete(s.conns, conn)
	s.mu.Unlock()
}

func (s *controlServer) readConn(conn net.Conn) {
	defer s.wg.Done()
	defer s.untrackConn(conn)
	defer conn.Close()

	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 4096), controlScannerMaxToken)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		var msg controlMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			s.logger.Warn("control message decode error: %s", err)
			continue
		}
		s.deliver(msg)
	}
}

func (s *controlServer) deliver(msg controlMessage) {
	if s.msgCh == nil {
		return
	}

	select {
	case s.msgCh <- msg:
	case <-s.done:
	}
}

// Close stops accepting connections, closes every active connection, waits for
// the accept/read goroutines and removes the socket directory.
func (s *controlServer) Close() {
	s.closeOnce.Do(func() {
		close(s.done)
		s.mu.Lock()
		s.closed = true
		conns := make([]net.Conn, 0, len(s.conns))
		for conn := range s.conns {
			conns = append(conns, conn)
		}
		s.mu.Unlock()

		if s.ln != nil {
			_ = s.ln.Close()
		}
		for _, conn := range conns {
			_ = conn.Close()
		}
		s.wg.Wait()
		if s.dir != "" {
			_ = os.RemoveAll(s.dir)
		}
	})
}
