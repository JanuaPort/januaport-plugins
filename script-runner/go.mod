module github.com/januaport/januaport-plugins/script-runner

go 1.27.5

// nur Entwicklung, ersetzt der Auftraggeber nach dem Push durch die Pseudo-Version des laufkern-Commits (#2065, SEC A8)
replace github.com/januaport/januaport-plugins/laufkern => ../laufkern

require (
	filippo.io/edwards25519 v1.2.0
	github.com/januaport/januaport-plugins/laufkern v0.0.0
	github.com/modelcontextprotocol/go-sdk v1.7.0
	github.com/robfig/cron/v3 v3.0.1
	golang.org/x/net v0.65.0
	golang.org/x/sys v0.51.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/google/jsonschema-go v0.4.3 // indirect
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sync v0.20.0 // indirect
	golang.org/x/time v0.15.0 // indirect
)
