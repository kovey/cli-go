module github.com/kovey/cli-go/examples/daemon

go 1.23.0

toolchain go1.23.9

require (
	github.com/kovey/cli-go/v2 v2.0.0
	github.com/kovey/debug-go v0.1.8
)

require (
	golang.org/x/sys v0.33.0 // indirect
	golang.org/x/term v0.32.0 // indirect
)

replace github.com/kovey/cli-go/v2 => ../../
