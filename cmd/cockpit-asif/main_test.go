package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// asif's dispatcher is KTON_ASIF. KTON_SHIM, the name before asif and the recorder tracer's library path,
// is not taken for it: the refusal names the new variable.
func TestRun_TakesTheDispatcherFromKTON_ASIFOnly(t *testing.T) {
	t.Setenv("KTON_ASIF", "")
	t.Setenv("KTON_SHIM", "/usr/lib/kton/libktontrace.so")
	_, err := run("cp")
	if err == nil || !strings.Contains(err.Error(), "KTON_ASIF is not set") {
		t.Errorf("only KTON_SHIM set: got %v", err)
	}
}

// asif sends no token: the dispatcher asks for none, and a variable left from before must not travel
// (MH 02.12.: no security infrastructure).
func TestSend_CarriesNoToken(t *testing.T) {
	t.Setenv("KTON_SHIM_TOKEN", "left-over")
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.Write([]byte(`{"exitCode":0,"note":"ok"}`))
	}))
	defer srv.Close()
	res, err := send(srv.URL, toolCall{Tool: "cp"})
	if err != nil || !strings.Contains(res.Note, "ok") {
		t.Fatalf("send: %v %v", res, err)
	}
	if auth != "" {
		t.Errorf("Authorization %q sent", auth)
	}
}
