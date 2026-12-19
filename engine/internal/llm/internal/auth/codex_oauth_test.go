package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/devlikebear/linetta/engine/internal/llm/internal/testutil"
)

func TestResolveCodexCredential_EnvOnly(t *testing.T) {
	token := makeJWTWithAccountID(t, "acc-env")
	t.Setenv("OPENAI_CODEX_OAUTH_TOKEN", token)
	t.Setenv("OPENAI_CODEX_REFRESH_TOKEN", "refresh-env")
	t.Setenv("OPENAI_CODEX_ACCOUNT_ID", "")

	cred, err := resolveCodexCredentialForTest(codexResolveTestOptions{})
	if err != nil {
		t.Fatalf("resolve codex credential: %v", err)
	}
	if cred.AccessToken != token {
		t.Fatalf("expected env access token, got %s", redacted(cred.AccessToken))
	}
	if cred.RefreshToken != "refresh-env" {
		t.Fatalf("expected env refresh token, got %s", redacted(cred.RefreshToken))
	}
	if cred.AccountID != "acc-env" {
		t.Fatalf("expected account id from jwt fallback, got %q", cred.AccountID)
	}
	if cred.Source != CodexCredentialSourceEnv {
		t.Fatalf("expected env source, got %q", cred.Source)
	}
}

func TestResolveCodexCredential_File(t *testing.T) {
	withCodexRefreshTokenStoreForTests(t, nil)
	home := t.TempDir()
	testutil.SetHome(t, home)
	t.Setenv("OPENAI_CODEX_OAUTH_TOKEN", "")
	t.Setenv("OPENAI_CODEX_REFRESH_TOKEN", "")
	t.Setenv("OPENAI_CODEX_ACCOUNT_ID", "")
	path := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"tokens":{"access_token":"file-access","refresh_token":"file-refresh","account_id":"acc-file"}}`), 0o644); err != nil {
		t.Fatalf("write auth file: %v", err)
	}

	cred, err := resolveCodexCredentialForTest(codexResolveTestOptions{})
	if err != nil {
		t.Fatalf("resolve codex credential: %v", err)
	}
	if cred.AccessToken != "file-access" {
		t.Fatalf("expected file access token, got %s", redacted(cred.AccessToken))
	}
	if cred.RefreshToken != "file-refresh" {
		t.Fatalf("expected file refresh token, got %s", redacted(cred.RefreshToken))
	}
	if cred.AccountID != "acc-file" {
		t.Fatalf("expected file account id, got %q", cred.AccountID)
	}
	if cred.Source != CodexCredentialSourceFile {
		t.Fatalf("expected file source, got %q", cred.Source)
	}
	if cred.SourcePath != path {
		t.Fatalf("expected source path %q, got %q", path, cred.SourcePath)
	}
}

func TestResolveCodexCredential_PrefersEnvOverFile(t *testing.T) {
	withCodexRefreshTokenStoreForTests(t, nil)
	home := t.TempDir()
	testutil.SetHome(t, home)
	path := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"tokens":{"access_token":"file-access","refresh_token":"file-refresh","account_id":"acc-file"}}`), 0o644); err != nil {
		t.Fatalf("write auth file: %v", err)
	}

	t.Setenv("OPENAI_CODEX_OAUTH_TOKEN", "env-access")
	t.Setenv("OPENAI_CODEX_REFRESH_TOKEN", "env-refresh")
	t.Setenv("OPENAI_CODEX_ACCOUNT_ID", "acc-env")
	cred, err := resolveCodexCredentialForTest(codexResolveTestOptions{})
	if err != nil {
		t.Fatalf("resolve codex credential: %v", err)
	}
	if cred.AccessToken != "env-access" {
		t.Fatalf("expected env access token, got %s", redacted(cred.AccessToken))
	}
	if cred.Source != CodexCredentialSourceEnv {
		t.Fatalf("expected env source, got %q", cred.Source)
	}
}

func TestRefreshCodexCredential_RequestBody(t *testing.T) {
	var captured url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("expected POST, got %s", r.Method)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Fatalf("expected form content type, got %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Fatalf("parse form: %v", err)
		}
		captured = r.PostForm
		_, _ = w.Write([]byte(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))
	}))
	defer srv.Close()

	cred, err := refreshCodexCredentialForTest(context.Background(), CodexCredential{
		AccessToken:  "old-access",
		RefreshToken: "old-refresh",
	}, codexRefreshTestOptions{
		TokenURL:    srv.URL,
		HTTPClient:  srv.Client(),
		PersistFile: false,
	})
	if err != nil {
		t.Fatalf("refresh codex credential: %v", err)
	}
	if captured.Get("grant_type") != "refresh_token" {
		t.Fatalf("expected grant_type refresh_token, got %q", captured.Get("grant_type"))
	}
	if captured.Get("refresh_token") != "old-refresh" {
		t.Fatalf("expected refresh token old-refresh, got %s", redacted(captured.Get("refresh_token")))
	}
	if captured.Get("client_id") != openAICodexOAuthClientID {
		t.Fatalf("expected client_id %q, got %q", openAICodexOAuthClientID, captured.Get("client_id"))
	}
	if cred.AccessToken != "new-access" {
		t.Fatalf("expected new access token, got %s", redacted(cred.AccessToken))
	}
	if cred.RefreshToken != "new-refresh" {
		t.Fatalf("expected new refresh token, got %s", redacted(cred.RefreshToken))
	}
}

func TestRefreshCodexCredential_RequiresFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"new-access","expires_in":3600}`))
	}))
	defer srv.Close()

	_, err := refreshCodexCredentialForTest(context.Background(), CodexCredential{
		AccessToken:  "old-access",
		RefreshToken: "old-refresh",
	}, codexRefreshTestOptions{
		TokenURL:    srv.URL,
		HTTPClient:  srv.Client(),
		PersistFile: false,
	})
	if err == nil {
		t.Fatal("expected missing fields error")
	}
	if !strings.Contains(err.Error(), "missing required fields") {
		t.Fatalf("expected missing required fields error, got %v", err)
	}
}

func TestRefreshCodexCredential_PersistAtomic(t *testing.T) {
	withCodexRefreshTokenStoreForTests(t, nil)
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"tokens":{"access_token":"old-access","refresh_token":"old-refresh","account_id":"acc-old"}}`), 0o644); err != nil {
		t.Fatalf("write auth file: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))
	}))
	defer srv.Close()

	_, err := refreshCodexCredentialForTest(context.Background(), CodexCredential{
		AccessToken:  "old-access",
		RefreshToken: "old-refresh",
		AccountID:    "acc-old",
		Source:       CodexCredentialSourceFile,
		SourcePath:   path,
	}, codexRefreshTestOptions{
		TokenURL:    srv.URL,
		HTTPClient:  srv.Client(),
		PersistFile: true,
	})
	if err != nil {
		t.Fatalf("refresh codex credential: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read auth file: %v", err)
	}
	var parsed struct {
		Tokens struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
			AccountID    string `json:"account_id"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse auth file: %v", err)
	}
	if parsed.Tokens.AccessToken != "new-access" {
		t.Fatalf("expected persisted access token new-access, got %s", redacted(parsed.Tokens.AccessToken))
	}
	if parsed.Tokens.RefreshToken != "new-refresh" {
		t.Fatalf("expected persisted refresh token new-refresh, got %s", redacted(parsed.Tokens.RefreshToken))
	}
	if parsed.Tokens.AccountID != "acc-old" {
		t.Fatalf("expected account id preserved, got %q", parsed.Tokens.AccountID)
	}

	matches, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".linetta-codex-auth-*"))
	if err != nil {
		t.Fatalf("glob temp files: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("expected no leftover temp files, got %v", matches)
	}
}

func makeJWTWithAccountID(t *testing.T, accountID string) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none"}`))
	payloadJSON := `{"https://api.openai.com/auth":{"chatgpt_account_id":"` + accountID + `"}}`
	payload := base64.RawURLEncoding.EncodeToString([]byte(payloadJSON))
	return header + "." + payload + ".sig"
}

type stubCodexRefreshTokenStore struct {
	name      string
	loadToken string
	loadErr   error
	saveErr   error
	savedPath string
	saved     string
}

func (s *stubCodexRefreshTokenStore) Name() string {
	if strings.TrimSpace(s.name) == "" {
		return "stub"
	}
	return s.name
}

func (s *stubCodexRefreshTokenStore) Load(path string) (string, error) {
	s.savedPath = path
	return s.loadToken, s.loadErr
}

func (s *stubCodexRefreshTokenStore) Save(path string, token string) error {
	s.savedPath = path
	s.saved = token
	return s.saveErr
}

func withCodexRefreshTokenStoreForTests(t *testing.T, store codexRefreshTokenStore) {
	t.Helper()
	prev := currentCodexRefreshTokenStore
	currentCodexRefreshTokenStore = func() codexRefreshTokenStore {
		return store
	}
	t.Cleanup(func() {
		currentCodexRefreshTokenStore = prev
	})
}

func TestResolveCodexCredential_FilePrefersSecureStoreRefreshToken(t *testing.T) {
	home := t.TempDir()
	testutil.SetHome(t, home)
	t.Setenv("OPENAI_CODEX_OAUTH_TOKEN", "")
	t.Setenv("OPENAI_CODEX_REFRESH_TOKEN", "")
	t.Setenv("OPENAI_CODEX_ACCOUNT_ID", "")
	path := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"tokens":{"access_token":"file-access","refresh_token":"file-refresh","account_id":"acc-file"}}`), 0o644); err != nil {
		t.Fatalf("write auth file: %v", err)
	}
	withCodexRefreshTokenStoreForTests(t, &stubCodexRefreshTokenStore{
		name:      "test-store",
		loadToken: "secure-refresh",
	})

	cred, err := resolveCodexCredentialForTest(codexResolveTestOptions{})
	if err != nil {
		t.Fatalf("resolve codex credential: %v", err)
	}
	if cred.RefreshToken != "secure-refresh" {
		t.Fatalf("expected secure-store refresh token, got %s", redacted(cred.RefreshToken))
	}
}

func TestRefreshCodexCredential_PersistUsesSecureStoreWhenAvailable(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"tokens":{"access_token":"old-access","refresh_token":"old-refresh","account_id":"acc-old"}}`), 0o644); err != nil {
		t.Fatalf("write auth file: %v", err)
	}

	store := &stubCodexRefreshTokenStore{name: "test-store"}
	withCodexRefreshTokenStoreForTests(t, store)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))
	}))
	defer srv.Close()

	_, err := refreshCodexCredentialForTest(context.Background(), CodexCredential{
		AccessToken:  "old-access",
		RefreshToken: "old-refresh",
		AccountID:    "acc-old",
		Source:       CodexCredentialSourceFile,
		SourcePath:   path,
	}, codexRefreshTestOptions{
		TokenURL:    srv.URL,
		HTTPClient:  srv.Client(),
		PersistFile: true,
	})
	if err != nil {
		t.Fatalf("refresh codex credential: %v", err)
	}
	if store.saved != "new-refresh" {
		t.Fatalf("expected secure store save new-refresh, got %q", store.saved)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read auth file: %v", err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse auth file: %v", err)
	}
	tokens, _ := parsed["tokens"].(map[string]any)
	if _, ok := tokens["refresh_token"]; ok {
		t.Fatal("expected refresh_token to be scrubbed from auth file")
	}
}

func TestRefreshCodexCredential_PersistFallsBackToFileWhenSecureStoreFails(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "auth.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"tokens":{"access_token":"old-access","refresh_token":"old-refresh","account_id":"acc-old"}}`), 0o644); err != nil {
		t.Fatalf("write auth file: %v", err)
	}

	withCodexRefreshTokenStoreForTests(t, &stubCodexRefreshTokenStore{
		name:    "test-store",
		saveErr: errors.New("save failed"),
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`))
	}))
	defer srv.Close()

	_, err := refreshCodexCredentialForTest(context.Background(), CodexCredential{
		AccessToken:  "old-access",
		RefreshToken: "old-refresh",
		AccountID:    "acc-old",
		Source:       CodexCredentialSourceFile,
		SourcePath:   path,
	}, codexRefreshTestOptions{
		TokenURL:    srv.URL,
		HTTPClient:  srv.Client(),
		PersistFile: true,
	})
	if err != nil {
		t.Fatalf("refresh codex credential: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read auth file: %v", err)
	}
	var parsed struct {
		Tokens struct {
			RefreshToken string `json:"refresh_token"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse auth file: %v", err)
	}
	if parsed.Tokens.RefreshToken != "new-refresh" {
		t.Fatalf("expected file fallback refresh token new-refresh, got %s", redacted(parsed.Tokens.RefreshToken))
	}
}

// The Codex OAuth paths are reached in production through the provider
// credential functions; these shorten the calls the tests above make.
type codexResolveTestOptions struct {
	CodexHome string
}

type codexRefreshTestOptions struct {
	TokenURL    string
	HTTPClient  *http.Client
	PersistFile bool
}

func resolveCodexCredentialForTest(opts codexResolveTestOptions) (CodexCredential, error) {
	return ResolveProviderCredential(ProviderAuthConfig{
		Provider:  "openai-codex",
		AuthMode:  "oauth",
		CodexHome: opts.CodexHome,
	})
}

func refreshCodexCredentialForTest(ctx context.Context, cred CodexCredential, opts codexRefreshTestOptions) (CodexCredential, error) {
	return RefreshProviderCredential(ctx, ProviderAuthConfig{
		Provider: "openai-codex",
		AuthMode: "oauth",
	}, cred, ProviderRefreshOptions{
		TokenURL:      opts.TokenURL,
		HTTPClient:    opts.HTTPClient,
		PersistSource: opts.PersistFile,
	})
}
