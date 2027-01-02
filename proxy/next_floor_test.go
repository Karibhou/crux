package proxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/crux/agent"
	"github.com/hivecommons/crux/config"
	"github.com/hivecommons/crux/upstreamproxy"
)

// Own-suite branch tests for the proxy functions the per-function coverage
// gate lists between the 75% floor and the next one (crux#595).

// nextFloorConn is a scripted connection: it reads from in and records what is
// written, or fails every write with writeErr.
type nextFloorConn struct {
	residueTestConn
	in io.Reader
}

func (c *nextFloorConn) Read(p []byte) (int, error) { return c.in.Read(p) }

func newNextFloorConn(in string, writeErr error) *nextFloorConn {
	return &nextFloorConn{residueTestConn: residueTestConn{writeErr: writeErr}, in: strings.NewReader(in)}
}

// nextFloorTimeout is a net.Error that timed out, with a chosen message.
type nextFloorTimeout string

func (e nextFloorTimeout) Error() string { return string(e) }
func (nextFloorTimeout) Timeout() bool   { return true }
func (nextFloorTimeout) Temporary() bool { return true }

func TestNextFloorSetAutonomyRepoLevelIgnoresIncompleteEntries(t *testing.T) {
	const repo = "next-floor/autonomy"
	t.Cleanup(func() { autonomyRepoLevels.Delete(repo) })

	SetAutonomyRepoLevel("  ", 3)
	if _, ok := autonomyRepoLevels.Load(""); ok {
		t.Error("a blank repo was stored")
	}
	for _, level := range []int{0, -1} {
		SetAutonomyRepoLevel(repo, level)
		if _, ok := autonomyRepoLevels.Load(repo); ok {
			t.Errorf("level %d was stored", level)
		}
	}
	SetAutonomyRepoLevel(" Next-Floor/Autonomy ", 4)
	if got, ok := autonomyRepoLevels.Load(repo); !ok || got != 4 {
		t.Errorf("stored level = %v, %v; want 4 under the folded name", got, ok)
	}
}

func TestNextFloorCheckGHEHostsInvalidSettings(t *testing.T) {
	const host = "ghe.next-floor.example"
	t.Cleanup(func() { unregisterGitHubHost(host) })
	for _, tc := range []struct {
		name, hosts, bundles string
		wantLog              string
		wantRegistered       bool
	}{
		{"host list is not JSON", "{", "", "invalid GHE host list", false},
		{"one bad host does not drop the good one", `["bad_host","` + host + `"]`, "", "invalid GHE host", true},
		{"bundle map is not JSON", "", "{", "invalid GHE CA bundle map", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(gheHostsEnv, tc.hosts)
			t.Setenv(gheCABundlesEnv, tc.bundles)
			var logs bytes.Buffer
			p := newTestProxy()
			p.logger = slog.New(slog.NewTextHandler(&logs, nil))
			p.checkGHEHosts()
			if !strings.Contains(logs.String(), tc.wantLog) {
				t.Errorf("log = %q, want it to mention %q", logs.String(), tc.wantLog)
			}
			if got := IsGitHubHost(host); got != tc.wantRegistered {
				t.Errorf("IsGitHubHost(%q) = %v, want %v", host, got, tc.wantRegistered)
			}
			if len(p.gheRoots) != 0 || len(p.gheTrust) != 0 {
				t.Errorf("trust recorded without a usable bundle: roots %v, trust %v", p.gheRoots, p.gheTrust)
			}
		})
	}
}

func TestNextFloorValidGHEHost(t *testing.T) {
	for host, want := range map[string]bool{
		"ghe.corp.example":                    true,
		"ghe-1.corp.example":                  true,
		"":                                    false,
		"github.com":                          false,
		"api.github.com":                      false,
		"192.0.2.1":                           false,
		"ghe..example":                        false,
		"-ghe.example":                        false,
		"ghe-.example":                        false,
		"ghe_1.example":                       false,
		"GHE.example":                         false,
		strings.Repeat("a", 64) + ".example":  false,
		strings.Repeat("a.", 127) + "example": false,
		strings.Repeat("a", 63) + ".example":  true,
	} {
		if got := validGHEHost(host); got != want {
			t.Errorf("validGHEHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestNextFloorGHERetryConfigFromEnv(t *testing.T) {
	for _, tc := range []struct {
		name, initial, max string
		want               gheRetryConfig
		warns              bool
	}{
		{"unset", "", "", gheRetryConfig{defaultGHERetryInitial, defaultGHERetryMax}, false},
		{"valid", "2s", "9s", gheRetryConfig{2 * time.Second, 9 * time.Second}, false},
		{"not a duration", "soon", "9s", gheRetryConfig{defaultGHERetryInitial, 9 * time.Second}, true},
		{"not positive", "2s", "-1s", gheRetryConfig{2 * time.Second, defaultGHERetryMax}, true},
		{"max below initial is raised", "10s", "3s", gheRetryConfig{10 * time.Second, 10 * time.Second}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(gheRetryInitialEnv, tc.initial)
			t.Setenv(gheRetryMaxEnv, tc.max)
			var logs bytes.Buffer
			p := &GitHubProxy{logger: slog.New(slog.NewTextHandler(&logs, nil))}
			if got := p.gheRetryConfigFromEnv(); got != tc.want {
				t.Errorf("config = %+v, want %+v", got, tc.want)
			}
			if got := strings.Contains(logs.String(), "invalid duration"); got != tc.warns {
				t.Errorf("warned = %v, want %v (log %q)", got, tc.warns, logs.String())
			}
		})
	}
}

func TestNextFloorNewGitHubProxyReportsCAFailure(t *testing.T) {
	dir := redirectCAPaths(t)
	CACertPath = filepath.Join(dir, "missing", "proxy-ca.pem")
	p, err := NewGitHubProxy(slog.Default(), "o", nil)
	if p != nil || !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), "CA setup") {
		t.Fatalf("unwritable CA path = %v, %v; want no proxy and a CA setup error", p, err)
	}
}

func TestNextFloorNewGitHubProxyEphemeralReportsCAFailure(t *testing.T) {
	old := rand.Reader
	rand.Reader = residueErrorReadCloser{}
	t.Cleanup(func() { rand.Reader = old })
	p, err := NewGitHubProxyEphemeral(slog.Default(), "o", nil)
	if p != nil || !errors.Is(err, errResidueInjected) || !strings.Contains(err.Error(), "CA setup") {
		t.Fatalf("failing CA generation = %v, %v; want no proxy and a CA setup error", p, err)
	}
}

func TestNextFloorProxyCopilotHTTPRelayFailures(t *testing.T) {
	const (
		modelsReq  = "GET /models HTTP/1.1\r\nHost: api.githubcopilot.com\r\n\r\n"
		messageReq = "POST /v1/messages HTTP/1.1\r\nHost: api.githubcopilot.com\r\nContent-Length: 13\r\n\r\n{\"model\":\"m\"}"
		okResp     = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: 2\r\n\r\n{}"
	)
	stall := nextFloorTimeout("i/o timeout")
	for _, tc := range []struct {
		name             string
		client, upstream *nextFloorConn
		wantLog          string
	}{
		{"upstream refuses the request", newNextFloorConn(modelsReq, nil), newNextFloorConn("", stall), "request relay timed out"},
		{"upstream never answers", newNextFloorConn(modelsReq, nil), &nextFloorConn{in: nextFloorStalledReader{}}, "upstream response read timed out"},
		{"client stops reading a plain response", newNextFloorConn(modelsReq, stall), newNextFloorConn(okResp, nil), "response relay timed out"},
		{"client stops reading a messages response", newNextFloorConn(messageReq, stall), newNextFloorConn(okResp, nil), "response relay timed out"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			p, _ := newTestProxyWithCA(t)
			p.logger = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
			p.proxyCopilotHTTP(tc.client, tc.upstream, "api.githubcopilot.com", "scanner")
			if !strings.Contains(logs.String(), tc.wantLog) {
				t.Errorf("log = %q, want it to mention %q", logs.String(), tc.wantLog)
			}
			if tc.client.Len() != 0 {
				t.Errorf("client received %q after the relay failed", tc.client.String())
			}
		})
	}
}

type nextFloorStalledReader struct{}

func (nextFloorStalledReader) Read([]byte) (int, error) { return 0, nextFloorTimeout("i/o timeout") }

func TestNextFloorIdentifyAgentFromReqPrefersSocketUID(t *testing.T) {
	dir := t.TempDir()
	tcp, tcp6 := filepath.Join(dir, "tcp"), filepath.Join(dir, "tcp6")
	// Port 43210 (A8CA) is owned by uid 2003; the uid is field 7.
	table := "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n" +
		"   0: 0100007F:A8CA 0100007F:480E 01 00000000:00000000 00:00000000 00000000  2003        0 1 0000000000000000 100 0 0 10 0\n"
	for path, data := range map[string]string{tcp: table, tcp6: "header\n"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	oldTCP, oldTCP6 := procNetTCPPath, procNetTCP6Path
	procNetTCPPath, procNetTCP6Path = tcp, tcp6
	t.Cleanup(func() { procNetTCPPath, procNetTCP6Path = oldTCP, oldTCP6 })

	req := httptest.NewRequest(http.MethodGet, "https://api.github.com/", nil)
	req.RemoteAddr = "127.0.0.1:43210"
	req.Header.Set("Proxy-Authorization", "hive quality")
	p := &GitHubProxy{
		proxyAdvisoryOK: true,
		uidMap:          &agent.UIDMap{BaseUID: 2001, Agents: map[string]int{"scanner": 2003}},
		logger:          slog.Default(),
	}
	if got := p.identifyAgentFromReq(req); got != "scanner" {
		t.Errorf("identity = %q, want the socket owner scanner over the claimed quality", got)
	}
}

func TestNextFloorNoteInferenceSendError(t *testing.T) {
	old := inferenceResilienceSettings.Load()
	t.Cleanup(func() { inferenceResilienceSettings.Store(old) })
	both := config.InferenceResilience{ConnectTimeout: time.Second, ResponseHeaderTimeout: time.Second}
	route := &InferenceRoute{Backend: "next-floor"}
	header := nextFloorTimeout("net/http: timeout awaiting response headers")
	dial := &net.OpError{Op: "dial", Err: nextFloorTimeout("i/o timeout")}

	for _, tc := range []struct {
		name     string
		settings config.InferenceResilience
		route    *InferenceRoute
		err      error
		want     string
	}{
		{"no error", both, route, nil, ""},
		{"no route", both, nil, header, ""},
		{"timeouts off", config.InferenceResilience{}, route, header, ""},
		{"not a network error", both, route, errResidueInjected, ""},
		{"a timeout neither setting explains", both, route, nextFloorTimeout("i/o timeout"), ""},
		{"dial timeout with only the header timeout on", config.InferenceResilience{ResponseHeaderTimeout: time.Second}, route, dial, ""},
		{"response header timeout", both, route, header, "kind=" + inferenceTimeoutResponseHeader},
		{"connect timeout", both, route, dial, "kind=" + inferenceTimeoutConnect},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SetInferenceResilience(tc.settings)
			var logs bytes.Buffer
			noteInferenceSendError(slog.New(slog.NewTextHandler(&logs, nil)), "scanner", tc.route, tc.err)
			if tc.want == "" && logs.Len() != 0 || !strings.Contains(logs.String(), tc.want) {
				t.Errorf("log = %q, want %q", logs.String(), tc.want)
			}
		})
	}

	// The metric is still counted without a logger; it must not panic.
	recordInferenceTimeout(nil, "scanner", "next-floor", inferenceTimeoutIdle, 0)
}

func TestNextFloorDecodeGraphQLUnicodeEscape(t *testing.T) {
	for _, tc := range []struct {
		in   string
		r    rune
		size int
		ok   bool
	}{
		{`\u002F`, '/', 6, true},
		{`\u002fmerge`, '/', 6, true},
		{`\u{2F}`, '/', 6, true},
		{`\u{1F600}x`, 0x1F600, 9, true},
		{`\u`, 0, 0, false},
		{`\n002F`, 0, 0, false},
		{`\u{}`, 0, 0, false},
		{`\u{2F`, 0, 0, false},
		{`\u{xyz}`, 0, 0, false},
		{`\u{110000}`, 0, 0, false},
		{`\u00`, 0, 0, false},
		{`\u00zz`, 0, 0, false},
	} {
		r, size, ok := decodeGraphQLUnicodeEscape(tc.in)
		if r != tc.r || size != tc.size || ok != tc.ok {
			t.Errorf("decode(%q) = %q, %d, %v; want %q, %d, %v", tc.in, r, size, ok, tc.r, tc.size, tc.ok)
		}
	}
	if _, ok := hexRune(""); ok {
		t.Error("hexRune accepted an empty digit string")
	}
}

func TestNextFloorEncodeNoEscapeKeepsTheOriginalOnFailure(t *testing.T) {
	orig := []byte(`{"body":"original"}`)
	out, ok := encodeNoEscape(map[string]json.RawMessage{"body": json.RawMessage(`{`)}, orig)
	if ok || !bytes.Equal(out, orig) {
		t.Errorf("invalid field = %q, %v; want the original body and false", out, ok)
	}
	out, ok = encodeNoEscape(map[string]json.RawMessage{"body": json.RawMessage(`"<b>"`)}, orig)
	if !ok || !strings.Contains(string(out), "<b>") {
		t.Errorf("valid field = %q, %v; want it re-encoded unescaped", out, ok)
	}
}

func TestNextFloorGetPRAuthorREST(t *testing.T) {
	p := newTestProxy()
	var body string
	var lookupErr error
	var asked string
	p.referenceLookup = func(u, _ string) ([]byte, error) {
		asked = u
		return []byte(body), lookupErr
	}
	pr := httptest.NewRequest(http.MethodPatch, "https://api.github.com/repos/o/r/pulls/12", nil)

	if got, err := p.getPRAuthorREST(httptest.NewRequest(http.MethodPatch, "https://api.github.com/repos/o/r/issues/12", nil), "scanner"); got != "" || err != nil || asked != "" {
		t.Errorf("non-PR path = %q, %v (asked %q); want no author and no lookup", got, err, asked)
	}
	body = `{"user":{"login":"person"}}`
	if got, err := p.getPRAuthorREST(pr, "scanner"); got != "person" || err != nil || !strings.HasSuffix(asked, "/repos/o/r/pulls/12") {
		t.Errorf("author = %q, %v (asked %q); want person", got, err, asked)
	}
	body = `{`
	if got, err := p.getPRAuthorREST(pr, "scanner"); got != "" || err == nil {
		t.Errorf("malformed answer = %q, %v; want an error", got, err)
	}
	lookupErr = errResidueInjected
	if got, err := p.getPRAuthorREST(pr, "scanner"); got != "" || !errors.Is(err, errResidueInjected) {
		t.Errorf("failed lookup = %q, %v; want the injected error", got, err)
	}
}

func TestNextFloorReferenceItemAuthor(t *testing.T) {
	req := httptest.NewRequest(http.MethodPatch, "https://api.github.com/repos/o/r/issues/7", nil)
	for _, tc := range []struct {
		name, body string
		lookupErr  error
		want       string
		wantErr    string
	}{
		{"author", `{"user":{"login":"person"}}`, nil, "person", ""},
		{"lookup fails", "", errResidueInjected, "", errResidueInjected.Error()},
		{"malformed answer", "{", nil, "", "unexpected end of JSON input"},
		{"no author", `{"user":null}`, nil, "", "item has no author"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestProxy()
			p.referenceLookup = func(string, string) ([]byte, error) { return []byte(tc.body), tc.lookupErr }
			got, err := p.referenceItemAuthor(req, ReferenceRepoPolicy{Repo: "o/r"}, 7)
			if got != tc.want || (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("author = %q, %v; want %q, error %q", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

func TestNextFloorDeltaLiteralStartsCommit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		delta string
		want  bool
	}{
		{"empty", "", false},
		{"size varint never ends", "\x80\x80", false},
		{"sizes only", "\x01\x01", false},
		{"reserved opcode", "\x01\x01\x00tree ", false},
		{"copy opcode", "\x01\x01\x90tree ", false},
		{"literal tree", "\x81\x01\x01\x05tree ", true},
		{"literal shorter than the marker", "\x01\x01\x03tree ", false},
		{"other literal", "\x01\x01\x05blob ", false},
	} {
		if got := deltaLiteralStartsCommit([]byte(tc.delta)); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNextFloorReadPackObjectHeader(t *testing.T) {
	read := func(s string) (int, int64, error) {
		return readPackObjectHeader(bufio.NewReader(strings.NewReader(s)))
	}
	if typ, size, err := read("\x95\x02"); typ != 1 || size != 5|2<<4 || err != nil {
		t.Errorf("two-byte header = %d, %d, %v; want type 1, size 37", typ, size, err)
	}
	for name, in := range map[string]string{"empty": "", "truncated continuation": "\x95"} {
		if _, _, err := read(in); !errors.Is(err, io.EOF) {
			t.Errorf("%s = %v, want EOF", name, err)
		}
	}
	if _, _, err := read(strings.Repeat("\xff", 12)); err == nil || !strings.Contains(err.Error(), "overflow") {
		t.Errorf("endless size = %v, want an overflow error", err)
	}
}

func TestNextFloorReviewQuarantinePrunesExpiredEntries(t *testing.T) {
	now := time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	q := &reviewRefusalQuarantine{now: func() time.Time { return now }}
	q.record("scanner", "o/r", 1)
	now = now.Add(reviewRefusalQuarantineWindow / 2)
	q.record("scanner", "o/r", 2)
	now = now.Add(reviewRefusalQuarantineWindow/2 + time.Second)
	q.record("scanner", "o/r", 3)

	if _, held := q.until[newReviewQuarantineKey("scanner", "o/r", 1)]; held {
		t.Error("recording did not prune the expired entry")
	}
	if len(q.until) != 2 || !q.blocked("scanner", "o/r", 2) || !q.blocked("scanner", "o/r", 3) {
		t.Errorf("live entries = %v, want PRs 2 and 3", q.until)
	}
}

func TestNextFloorReviewPathNumber(t *testing.T) {
	for in, want := range map[string]int{"42": 42, "": 0, "junk": 0, "99999999999999999999": 0} {
		if got := reviewPathNumber(in); got != want {
			t.Errorf("reviewPathNumber(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestNextFloorSandboxRelayHandleConnRefusals(t *testing.T) {
	h := newRelayHarness(t, nil)
	cp := startTestConnectProxy(t)
	sel, err := upstreamproxy.New("http://"+cp.ln.Addr().String(), nil, nil, "test")
	if err != nil {
		t.Fatal(err)
	}
	h.relay.p.SetUpstreamProxy(sel)
	h.relay.resolve = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
	}
	proxyURL, _, release, err := h.relay.Enroll("scanner")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	u, err := url.Parse(proxyURL)
	if err != nil {
		t.Fatal(err)
	}
	key, _ := u.User.Password()
	signed := &http.Request{Header: http.Header{}}
	signed.SetBasicAuth(u.User.Username(), key)
	auth := "Proxy-Authorization: " + signed.Header.Get("Authorization") + "\r\n"

	for _, tc := range []struct {
		name, request string
		status        int
		body          string
	}{
		{"not HTTP", "garbage\r\n\r\n", 0, ""},
		{"no key", "CONNECT api.github.com:443 HTTP/1.1\r\nHost: api.github.com:443\r\n\r\n", http.StatusProxyAuthRequired, "authentication required"},
		{"plain HTTP proxying", "GET http://api.github.com/ HTTP/1.1\r\nHost: api.github.com\r\n" + auth + "\r\n", http.StatusForbidden, "HTTPS CONNECT only"},
		{"another port", "CONNECT api.github.com:22 HTTP/1.1\r\nHost: api.github.com:22\r\n" + auth + "\r\n", http.StatusForbidden, "port 443 only"},
		// Without a port the target defaults to 443, so it reaches the tunnel
		// guard instead of the port refusal.
		{"no port", "CONNECT internal.corp.test HTTP/1.1\r\nHost: internal.corp.test\r\n" + auth + "\r\n", http.StatusForbidden, "destination is not allowed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := newNextFloorConn(tc.request, nil)
			h.relay.handleConn(conn)
			got := conn.String()
			if tc.status == 0 {
				if got != "" {
					t.Errorf("unparseable request was answered: %q", got)
				}
				return
			}
			if !strings.HasPrefix(got, fmt.Sprintf("HTTP/1.1 %d ", tc.status)) || !strings.Contains(got, tc.body) {
				t.Errorf("answer = %q, want %d mentioning %q", got, tc.status, tc.body)
			}
		})
	}
	if n := h.dials.Load(); n != 0 {
		t.Errorf("refused requests dialed upstream %d times", n)
	}
}
