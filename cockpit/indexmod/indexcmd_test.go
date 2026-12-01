package indexmod

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kton-protocol/kton-cockpit/internal/index/oxigraph"
)

// ai1's daemon scripts parse `cockpit index status --json` and `index registries --json`: the shape of
// both is pinned, field by field, so moving the commands into the module cannot change it.
func TestIndexJSON_StatusAndRegistriesKeepTheirShape(t *testing.T) {
	stale := true
	status, err := json.Marshal(IndexStatus{Kind: "oxigraph", URL: "u", Store: "s", Warnings: []string{"w"},
		Daemon:   &IndexDaemon{URL: "u", Container: "c", Answering: true, Image: "i", Schema: 1, Memory: "2g", Registries: 3},
		Building: []oxigraph.Building{{Slot: "s", Repo: "r", Since: time.Unix(0, 0).UTC(), Phase: "p", PID: 4}}})
	if err != nil {
		t.Fatal(err)
	}
	const wantStatus = `{"kind":"oxigraph","url":"u","daemon":{"url":"u","container":"c","answering":true,"image":"i","schema":1,"memory":"2g","registries":3},` +
		`"store":"s","warnings":["w"],"building":[{"slot":"s","repo":"r","since":"1970-01-01T00:00:00Z","phase":"p","pid":4}]}`
	if string(status) != wantStatus {
		t.Errorf("index status --json changed:\n got %s\nwant %s", status, wantStatus)
	}
	regs, err := json.Marshal(IndexRegistries{Kind: "oxigraph", Answering: true,
		Registries: []oxigraph.Registry{{ID: "i", Dir: "d", Records: 1, Keys: []string{"k"}, Cursor: 2, Stale: &stale,
			ReadBy: []oxigraph.RegistryReader{{Root: "r", LastRead: "t"}}}},
		Roots: []IndexRoot{{Root: "r", Problem: "p", Packages: []IndexPackage{{Name: "n", Package: "p", Revision: "v"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	const wantRegs = `{"kind":"oxigraph","answering":true,"registries":[{"id":"i","dir":"d","records":1,"keys":["k"],"cursor":2,"stale":true,` +
		`"readBy":[{"root":"r","lastRead":"t"}]}],"roots":[{"root":"r","packages":[{"name":"n","package":"p","revision":"v"}],"problem":"p"}]}`
	if string(regs) != wantRegs {
		t.Errorf("index registries --json changed:\n got %s\nwant %s", regs, wantRegs)
	}
}
