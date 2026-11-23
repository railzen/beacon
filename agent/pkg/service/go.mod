module github.com/railzen/beacon/agent/pkg/service

go 1.26.0

require (
	github.com/railzen/beacon/agent/pkg/xsyslog v0.0.0
	golang.org/x/sys v0.28.0
)

require github.com/ebitengine/purego v0.8.1 // indirect

replace github.com/railzen/beacon/agent/pkg/xsyslog => ../xsyslog
