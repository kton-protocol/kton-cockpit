package oxigraph

import (
	"context"
	"testing"
)

// What busy.lock costs one request: open, a shared lock, the time touched, closed. A warm ask makes two requests.
func BenchmarkBusy(b *testing.B) {
	d := &Daemon{Dir: b.TempDir()}
	ctx := context.Background()
	for b.Loop() {
		d.busy(ctx)()
	}
}
