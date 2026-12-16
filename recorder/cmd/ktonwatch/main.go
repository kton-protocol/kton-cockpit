// Command ktonwatch is the watcher as a program of its own (recorder/install.sh installs it): package
// recorder/ktonwatch, with every backend the stock cockpit links, so the registries of any recorded
// repository are served in process. A released cockpit runs the same watcher as `cockpit ktonwatch …`.
//
//	ktonwatch -log trace.tsv [-project DIR] [-env a,b] [-json out.json] [-origins exec.jsonl] [-once] [-noise]
//	ktonwatch serve [-dir TRACE_DIR] [-store DIR] [-listen 127.0.0.1:8378] [-idle 15m]
//	ktonwatch prune [-older 14d] … [-dry-run]
package main

import (
	"os"

	_ "github.com/kton-protocol/kton-cockpit/cockpit/defaults"
	"github.com/kton-protocol/kton-cockpit/recorder/ktonwatch"
)

func main() { ktonwatch.Main(os.Args[1:]) }
