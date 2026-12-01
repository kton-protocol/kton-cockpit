package indexmod

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"kton.dev/plankton/keys"

	"github.com/kton-protocol/kton-cockpit/cockpit"
	"github.com/kton-protocol/kton-cockpit/internal/config"
	"github.com/kton-protocol/kton-cockpit/internal/keyload"
	"github.com/kton-protocol/kton-cockpit/internal/mcpsurface"
	"github.com/kton-protocol/kton-cockpit/internal/testrepo"
)

// The tests drive the verbs in the MCP handler shape, as the core's own tests do: a result flagged
// IsError on refusal, which is also exactly what the tool surface exposes.

func Publish(ctx context.Context, req *mcp.CallToolRequest, in cockpit.PublishRequest) (*mcp.CallToolResult, cockpit.PublishResult, error) {
	return mcpsurface.Handler(cockpit.New(cockpit.Start{}).Publish)(ctx, req, in)
}

func Say(ctx context.Context, req *mcp.CallToolRequest, in cockpit.SayRequest) (*mcp.CallToolResult, cockpit.SayResult, error) {
	return mcpsurface.Handler(cockpit.New(cockpit.Start{}).Say)(ctx, req, in)
}

func Ask(ctx context.Context, req *mcp.CallToolRequest, in cockpit.AskRequest) (*mcp.CallToolResult, cockpit.AskResult, error) {
	return mcpsurface.Handler(cockpit.New(cockpit.Start{}).Ask)(ctx, req, in)
}

// errText renders a tool result's content as text.
func errText(result *mcp.CallToolResult) string {
	var b strings.Builder
	for _, c := range result.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String()
}

// publishOne runs a real publish of one input and one output and returns its result.
func publishOne(t *testing.T, r *testrepo.Repo) cockpit.PublishResult {
	t.Helper()
	r.Write(t, "data/in.csv", "id,value\n1,42\n")
	r.Write(t, "data/analyse.py", "print('deterministic')\n")
	r.Write(t, "data/out.csv", "id,result\n1,84\n")
	result, out, err := Publish(context.Background(), nil, cockpit.PublishRequest{
		Inputs:  []string{"data/in.csv", "data/analyse.py"},
		Outputs: []string{"data/out.csv"},
		Cmd:     "python data/analyse.py data/in.csv > data/out.csv",
	})
	if err != nil || result.IsError {
		t.Fatalf("publish failed: %v %s", err, errText(result))
	}
	return out
}

// describesRepo admits describes and rationale the way `cockpit init` does.
func describesRepo(t *testing.T) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := r.Config(t).Raw
	raw.Claims.AllowedTemplates = append(raw.Claims.AllowedTemplates, "describes", "rationale")
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

func sayValue(t *testing.T, subject, template, value string) string {
	t.Helper()
	res, out, err := Say(context.Background(), nil, cockpit.SayRequest{Subject: subject, Template: template,
		Fields: map[string]string{"value": value}})
	if err != nil || res.IsError {
		t.Fatalf("say %s: err=%v result=%+v", template, err, errText(res))
	}
	return out.ClaimID
}

const testImage = "oci://alpine@sha256:d9e853e87e55526f6b2917df91a2115c36dd7c696a35be12163d44e6e2a4b6bc"

func executingRepo(t *testing.T, network bool) *testrepo.Repo {
	t.Helper()
	r := testrepo.New(t)
	raw := testrepo.DefaultConfig()
	raw.Execution = config.Execution{Image: testImage, Network: network}
	r.WriteConfig(t, raw)
	r.Use(t)
	return r
}

func refusalOf(t *testing.T, err error) *cockpit.Refusal {
	t.Helper()
	var r *cockpit.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("expected a *Refusal, got %T: %v", err, err)
	}
	return r
}

const testPass = "correct horse battery staple 8841"

// passphraseIs puts a passphrase where a CI run has it: the environment. A test starts and ends with
// nothing held, so one test's value never answers another's.
func passphraseIs(t *testing.T, pass string) {
	t.Helper()
	keys.ForgetEnvPassphrase()
	keyload.SetOneShot(false)
	t.Cleanup(func() { keyload.Forget() })
	os.Unsetenv(keys.EnvPassphrase)
	if pass != "" {
		t.Setenv(keys.EnvPassphrase, pass)
	}
}

// encryptInPlace turns the plain key at path into the encrypted form of the same seed.
func encryptInPlace(t *testing.T, path, pass string) {
	t.Helper()
	priv, err := keys.Load(path, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := keys.MarshalEncrypted(priv, []byte(pass))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// snapshot is a digest of everything the repository holds but its git directory, and its HEAD.
func snapshot(t *testing.T, r *testrepo.Repo) string {
	t.Helper()
	var lines []string
	err := filepath.WalkDir(r.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		if !d.IsDir() {
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			sum := sha256.Sum256(b)
			lines = append(lines, p+" "+hex.EncodeToString(sum[:]))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(lines)
	return r.HeadSHA(t) + "\n" + strings.Join(lines, "\n")
}
