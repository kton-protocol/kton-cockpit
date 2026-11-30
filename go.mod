module github.com/kton-protocol/kton-cockpit

go 1.25.0

require (
	github.com/google/jsonschema-go v0.4.3
	github.com/modelcontextprotocol/go-sdk v1.6.1
	kton.dev/nekton v0.5.3-0.20261130124243-d65564a7850b
	kton.dev/plankton v0.5.3-0.20261130124243-d65564a7850b
)

require github.com/gitmick/ktonpkg v0.10.2

require (
	golang.org/x/crypto v0.33.0 // indirect
	golang.org/x/term v0.29.0
)

require (
	github.com/segmentio/asm v1.1.3 // indirect
	github.com/segmentio/encoding v0.5.4 // indirect
	github.com/yosida95/uritemplate/v3 v3.0.2 // indirect
	golang.org/x/oauth2 v0.35.0 // indirect
	golang.org/x/sys v0.41.0
	kton.dev/kton v0.5.3-0.20261130124243-d65564a7850b
)

// The kernel CLIs the tests and examples/lib build from this go.mod. Naming them keeps their own
// imports (plankton/keys: x/crypto, x/term) in go.sum. internal/keyload imports plankton/keys and
// x/term itself (ADR-021).
tool (
	kton.dev/nekton/cmd/nekton
	kton.dev/plankton/cmd/plankton
)
