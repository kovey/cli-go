package app

import "github.com/kovey/debug-go/debug"

// Logger receives daemon lifecycle logs. The default implementation forwards
// to github.com/kovey/debug-go/debug.
type Logger interface {
	Info(format string, args ...any)
	Warn(format string, args ...any)
	Error(format string, args ...any)
}

type debugLogger struct{}

func (debugLogger) Info(format string, args ...any) {
	debug.Info(format, args...)
}

func (debugLogger) Warn(format string, args ...any) {
	debug.Warn(format, args...)
}

func (debugLogger) Error(format string, args ...any) {
	debug.Erro(format, args...)
}

var defaultLogger Logger = debugLogger{}

func (d *Daemon) logger() Logger {
	if d != nil && d.cfg.Logger != nil {
		return d.cfg.Logger
	}

	return defaultLogger
}

func (d *Daemon) logInfo(format string, args ...any) {
	d.logger().Info(format, args...)
}

func (d *Daemon) logWarn(format string, args ...any) {
	d.logger().Warn(format, args...)
}

func (d *Daemon) logError(format string, args ...any) {
	d.logger().Error(format, args...)
}

func appLogger(a AppInterface) Logger {
	if a != nil {
		if provider, ok := a.(interface{ logger() Logger }); ok {
			return provider.logger()
		}
	}

	return defaultLogger
}
