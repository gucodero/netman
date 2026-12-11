module example.com/tareas

go 1.26.0

require (
	github.com/gucodero/netman v0.14.0
	github.com/gucodero/newman v0.10.0
)

require (
	github.com/dominikbraun/graph v0.23.0 // indirect
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/gucodero/tagman v0.3.0 // indirect
	github.com/modelcontextprotocol/go-sdk v1.9.0 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/mod v0.43.0 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	golang.org/x/time v0.15.0 // indirect
	golang.org/x/tools v0.53.0 // indirect
)

tool github.com/gucodero/netman/cmd/netman

replace github.com/gucodero/netman => ../../..
