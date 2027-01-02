package agent

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hivecommons/crux/internal/testutil"
)

func TestProductionEvidenceRootsDecisions(t *testing.T) {
	t.Setenv("HIVE_SHARED_AGENT_HOME", "0")
	home := t.TempDir()
	workDir := t.TempDir()
	fleet := WatchdogFleet{M: &Manager{workDir: workDir}}
	const name = "test-agent"
	agent := &AgentProcess{UID: 1001}
	xdgHome := AgentHome(name, agent.UID, "copilot")
	decisions := map[string][]productionEvidenceRoot{
		"claude": {{path: filepath.Join(home, ".claude", "projects", claudeProjectDirName(filepath.Join(workDir, name))), maxDepth: productionScanMaxDepth}},
		"codex":  {{path: filepath.Join(codexHomePath(name), "sessions"), maxDepth: codexProductionScanMaxDepth}},
		"agy":    {{path: filepath.Join(home, ".antigravity-cli"), maxDepth: productionScanMaxDepth}},
		"gemini": {{path: filepath.Join(home, ".gemini", "tmp"), maxDepth: productionScanMaxDepth}},
		"copilot": {
			{path: filepath.Join(xdgHome, ".local", "state", "github-copilot"), maxDepth: productionScanMaxDepth},
			{path: filepath.Join(xdgHome, ".local", "state", "copilot"), maxDepth: productionScanMaxDepth},
			{path: filepath.Join(xdgHome, ".local", "share", "github-copilot"), maxDepth: productionScanMaxDepth},
			{path: filepath.Join(xdgHome, ".local", "share", "copilot"), maxDepth: productionScanMaxDepth},
		},
		// These CLIs rely on pane changes for production evidence.
		"goose": nil, "pi": nil, "bob": nil, "aider": nil,
		"opencode": nil, "kilo": nil, "muse": nil, "omp": nil,
		"openhands": nil, "omnigent": nil, "cline": nil, "qwen": nil,
		"crush": nil, "droid": nil, "codewhale": nil, "kiro": nil,
		"grok": nil, "hermes": nil, "openclaw": nil,
	}
	testutil.CheckCLIBackendDecisions(t, decisions, func(backend string, want []productionEvidenceRoot) {
		if got := fleet.productionEvidenceRoots(name, agent, backend, home); !reflect.DeepEqual(got, want) {
			t.Errorf("productionEvidenceRoots(%q) = %v, want %v", backend, got, want)
		}
	})
	if got := fleet.productionEvidenceRoots(name, &AgentProcess{}, "copilot", home); got != nil {
		t.Errorf("Copilot without an isolated XDG home: roots = %v, want nil", got)
	}
	if got := fleet.productionEvidenceRoots(name, agent, "unknown", home); got != nil {
		t.Errorf("unknown backend: roots = %v, want nil", got)
	}
}

func TestBackendAuthAvailableDecisions(t *testing.T) {
	m := &Manager{copilotAuthToken: "test-token"}
	m.SetBobAPIKeyResolver(func() string { return "test-key" })
	decisions := map[string]bool{
		"claude": true, "copilot": true, "bob": true,
		// The dashboard reports unknown shared auth state for these CLIs.
		"goose": false, "codex": false, "pi": false, "aider": false,
		"gemini": false, "agy": false, "opencode": false, "kilo": false,
		"muse": false, "omp": false, "openhands": false, "omnigent": false,
		"cline": false, "qwen": false, "crush": false, "droid": false,
		"codewhale": false, "kiro": false, "grok": false, "hermes": false,
		"openclaw": false,
	}
	testutil.CheckCLIBackendDecisions(t, decisions, func(backend string, wantKnown bool) {
		available, known := m.BackendAuthAvailable(backend)
		// Claude reads the pod's shared credentials. Its known result is
		// deterministic even when those credentials are absent or expired.
		if known != wantKnown || (backend != "claude" && available != wantKnown) {
			t.Errorf("BackendAuthAvailable(%q) = (%t, %t), want known=%t and, except for Claude, available=%t",
				backend, available, known, wantKnown, wantKnown)
		}
	})
}

func TestCredentialFileProvesDecisions(t *testing.T) {
	emptySharedPaths(t)
	emptyCodexSharedPath(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	writeClaudeCreds(t, sharedClaudeCredentialPath)
	if err := os.WriteFile(sharedCopilotConfigPath, []byte(`{"copilotTokens":{"github.com":"tok"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	writeCodexAuth(t, codexSharedAuthFile, `{"tokens":{"access_token":"tok"}}`)

	m := &Manager{}
	decisions := map[string]bool{
		"claude": true, "copilot": true, "codex": true,
		// These CLIs have no credential-file probe.
		"goose": false, "pi": false, "bob": false, "aider": false,
		"gemini": false, "agy": false, "opencode": false, "kilo": false,
		"muse": false, "omp": false, "openhands": false, "omnigent": false,
		"cline": false, "qwen": false, "crush": false, "droid": false,
		"codewhale": false, "kiro": false, "grok": false, "hermes": false,
		"openclaw": false,
	}
	testutil.CheckCLIBackendDecisions(t, decisions, func(backend string, want bool) {
		if got := m.credentialFileProves("test-agent", 0, backend); got != want {
			t.Errorf("credentialFileProves(%q) = %t, want %t", backend, got, want)
		}
		if available, known := m.AgentAuthState("test-agent", 0, backend, false, false); available != want || known != (want || backend == "bob") {
			t.Errorf("AgentAuthState(%q) = (%t, %t), want (%t, %t)", backend, available, known, want, want || backend == "bob")
		}
	})
}
