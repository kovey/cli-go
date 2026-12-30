package app

import (
	"fmt"
	"io"
	"os"
	"time"
)

// RestartPolicy controls when the daemon supervisor restarts a worker.
type RestartPolicy int

const (
	RestartAlways RestartPolicy = iota
	RestartOnFailure
	RestartNever
)

func (p RestartPolicy) String() string {
	switch p {
	case RestartAlways:
		return "always"
	case RestartOnFailure:
		return "on-failure"
	case RestartNever:
		return "never"
	default:
		return fmt.Sprintf("RestartPolicy(%d)", int(p))
	}
}

// DaemonConfig holds the tunable daemon lifecycle parameters.
type DaemonConfig struct {
	StartTimeout           time.Duration
	StartPollInterval      time.Duration
	StopTimeout            time.Duration
	ShutdownTimeout        time.Duration
	RestartInitial         time.Duration
	RestartMax             time.Duration
	RestartJitter          float64
	HealthyUptime          time.Duration
	RestartPolicy          RestartPolicy
	RestartMaxCount        int
	RestartWindow          time.Duration
	HealthCheckInterval    time.Duration
	HealthFailureThreshold int
	ParentPollInterval     time.Duration
	EnvReloadInterval      time.Duration
	HeartbeatInterval      time.Duration
	HeartbeatTimeout       time.Duration
}

// Clock provides the current time; tests may inject a fake implementation.
type Clock interface {
	Now() time.Time
}

type realClock struct{}

func (realClock) Now() time.Time {
	return time.Now()
}

// Config is the per-instance configuration for an App/Daemon.
type Config struct {
	Daemon      DaemonConfig
	Logger      Logger
	Output      io.Writer
	ErrorOutput io.Writer
	EnvFile     string
	Clock       Clock
}

// Option mutates a Config when constructing an App/Daemon.
type Option func(*Config)

// DefaultConfig returns the default configuration.
func DefaultConfig() Config {
	return Config{
		Daemon: DaemonConfig{
			StartTimeout:           10 * time.Second,
			StartPollInterval:      100 * time.Millisecond,
			StopTimeout:            30 * time.Second,
			ShutdownTimeout:        25 * time.Second,
			RestartInitial:         time.Second,
			RestartMax:             30 * time.Second,
			RestartJitter:          0,
			HealthyUptime:          60 * time.Second,
			RestartPolicy:          RestartAlways,
			RestartMaxCount:        0,
			RestartWindow:          time.Duration(0),
			HealthCheckInterval:    5 * time.Second,
			HealthFailureThreshold: 3,
			ParentPollInterval:     time.Second,
			EnvReloadInterval:      time.Second,
			HeartbeatInterval:      time.Second,
			HeartbeatTimeout:       5 * time.Second,
		},
		Output:      os.Stdout,
		ErrorOutput: os.Stderr,
		EnvFile:     ".env",
		Clock:       realClock{},
	}
}

func WithConfig(c Config) Option {
	return func(cfg *Config) {
		*cfg = c
	}
}

func WithDaemonConfig(d DaemonConfig) Option {
	return func(cfg *Config) {
		cfg.Daemon = d
	}
}

func WithLogger(l Logger) Option {
	return func(cfg *Config) {
		cfg.Logger = l
	}
}

func WithOutput(w io.Writer) Option {
	return func(cfg *Config) {
		cfg.Output = w
	}
}

func WithErrorOutput(w io.Writer) Option {
	return func(cfg *Config) {
		cfg.ErrorOutput = w
	}
}

func WithoutEnv() Option {
	return func(cfg *Config) {
		cfg.EnvFile = ""
	}
}

func WithEnvFile(path string) Option {
	return func(cfg *Config) {
		cfg.EnvFile = path
	}
}

func WithClock(c Clock) Option {
	return func(cfg *Config) {
		cfg.Clock = c
	}
}

func (d *Daemon) clock() Clock {
	if d != nil && d.cfg.Clock != nil {
		return d.cfg.Clock
	}

	return realClock{}
}

func (d *Daemon) startTimeout() time.Duration {
	if d != nil && d.cfg.Daemon.StartTimeout > 0 {
		return d.cfg.Daemon.StartTimeout
	}

	return defaultStartTimeout
}

func (d *Daemon) startPollInterval() time.Duration {
	if d != nil && d.cfg.Daemon.StartPollInterval > 0 {
		return d.cfg.Daemon.StartPollInterval
	}

	return defaultStartPollInterval
}

func (d *Daemon) stopTimeout() time.Duration {
	if d != nil && d.cfg.Daemon.StopTimeout > 0 {
		return d.cfg.Daemon.StopTimeout
	}

	return defaultStopTimeout
}

func (d *Daemon) shutdownTimeout() time.Duration {
	if d != nil && d.cfg.Daemon.ShutdownTimeout > 0 {
		return d.cfg.Daemon.ShutdownTimeout
	}

	return defaultShutdownTimeout
}

func (d *Daemon) healthCheckInterval() time.Duration {
	if d != nil && d.cfg.Daemon.HealthCheckInterval > 0 {
		return d.cfg.Daemon.HealthCheckInterval
	}

	return defaultHealthCheckInterval
}

func (d *Daemon) healthFailureThreshold() int {
	if d != nil && d.cfg.Daemon.HealthFailureThreshold > 0 {
		return d.cfg.Daemon.HealthFailureThreshold
	}

	return defaultHealthFailureThreshold
}

func (d *Daemon) parentPollInterval() time.Duration {
	if d != nil && d.cfg.Daemon.ParentPollInterval > 0 {
		return d.cfg.Daemon.ParentPollInterval
	}

	return defaultParentPollInterval
}

func (d *Daemon) envReloadInterval() time.Duration {
	if d != nil && d.cfg.Daemon.EnvReloadInterval > 0 {
		return d.cfg.Daemon.EnvReloadInterval
	}

	return defaultEnvReloadInterval
}

func (d *Daemon) restartInitial() time.Duration {
	if d != nil && d.cfg.Daemon.RestartInitial > 0 {
		return d.cfg.Daemon.RestartInitial
	}

	return defaultRestartInitial
}

func (d *Daemon) restartMax() time.Duration {
	if d != nil && d.cfg.Daemon.RestartMax > 0 {
		return d.cfg.Daemon.RestartMax
	}

	return defaultRestartMax
}

func (d *Daemon) restartJitter() float64 {
	if d == nil {
		return 0
	}

	return d.cfg.Daemon.RestartJitter
}

func (d *Daemon) healthyUptime() time.Duration {
	if d != nil && d.cfg.Daemon.HealthyUptime > 0 {
		return d.cfg.Daemon.HealthyUptime
	}

	return defaultHealthyUptime
}

// restartPolicy returns the configured policy. RestartAlways is the zero value,
// so a daemon with a zero-value Config keeps the always-restart default.
func (d *Daemon) restartPolicy() RestartPolicy {
	if d == nil {
		return RestartAlways
	}

	return d.cfg.Daemon.RestartPolicy
}

func (d *Daemon) restartMaxCount() int {
	if d == nil {
		return 0
	}

	return d.cfg.Daemon.RestartMaxCount
}

func (d *Daemon) restartWindow() time.Duration {
	if d == nil {
		return 0
	}

	return d.cfg.Daemon.RestartWindow
}

const (
	defaultStartTimeout           = 10 * time.Second
	defaultStartPollInterval      = 100 * time.Millisecond
	defaultStopTimeout            = 30 * time.Second
	defaultHealthCheckInterval    = 5 * time.Second
	defaultHealthFailureThreshold = 3
	defaultParentPollInterval     = time.Second
	defaultEnvReloadInterval      = time.Second
	defaultHeartbeatInterval      = time.Second
	defaultHeartbeatTimeout       = 5 * time.Second
)

func (d *Daemon) heartbeatInterval() time.Duration {
	if d != nil && d.cfg.Daemon.HeartbeatInterval > 0 {
		return d.cfg.Daemon.HeartbeatInterval
	}

	return defaultHeartbeatInterval
}

func (d *Daemon) heartbeatTimeout() time.Duration {
	if d != nil && d.cfg.Daemon.HeartbeatTimeout > 0 {
		return d.cfg.Daemon.HeartbeatTimeout
	}

	return defaultHeartbeatTimeout
}
