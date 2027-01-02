package oci

import (
	"encoding/base64"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeDockerConfig(t *testing.T, contents string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_CONFIG", dir)
}

// captureWarnings swaps in a slog handler recording WARN-level messages, so
// the noisy-vs-quiet split below is asserted rather than assumed.
func captureWarnings(t *testing.T) *strings.Builder {
	t.Helper()
	var buf strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func TestCredentialsForStaticAuth(t *testing.T) {
	auth := base64.StdEncoding.EncodeToString([]byte("alice:hunter2"))
	writeDockerConfig(t, fmt.Sprintf(`{"auths":{"registry.example.com":{"auth":%q}}}`, auth))

	user, pass, ok := credentialsFor("registry.example.com")
	if !ok || user != "alice" || pass != "hunter2" {
		t.Fatalf("credentialsFor() = %q, %q, %v; want alice, hunter2, true", user, pass, ok)
	}
}

func TestCredentialsForUnknownHost(t *testing.T) {
	auth := base64.StdEncoding.EncodeToString([]byte("alice:hunter2"))
	writeDockerConfig(t, fmt.Sprintf(`{"auths":{"registry.example.com":{"auth":%q}}}`, auth))

	if _, _, ok := credentialsFor("other.example.com"); ok {
		t.Fatal("expected no credentials for an unconfigured host")
	}
}

// An ABSENT config file is the overwhelmingly common case (every public pull
// on a host that never logged in anywhere) and must stay silent.
func TestCredentialsForNoConfigFileIsQuiet(t *testing.T) {
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials without a config file")
	}
	if logs.Len() != 0 {
		t.Fatalf("expected no warning for an absent config file, got: %s", logs.String())
	}
}

// A config file that exists but cannot be parsed is a misconfiguration, not an
// absence: staying quiet leaves the operator with a bare 401 and no hint that
// the credential file they wrote is unreadable.
func TestCredentialsForMalformedConfigWarns(t *testing.T) {
	writeDockerConfig(t, `not json`)
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials from a malformed config file")
	}
	if !strings.Contains(logs.String(), "config.json") {
		t.Fatalf("expected a warning naming the unparseable config, got: %s", logs.String())
	}
}

// A config that is PRESENT but unreadable must warn, unlike an absent one.
// In production this is the home's inherited service entry failing to reach the
// account read: the pull silently downgrades to anonymous while the operator
// sees a file they can read perfectly well themselves. Reproduced here with a
// directory standing in for the file, which fails the read on every platform —
// chmod 0o000 does not, since Windows maps mode bits only to the read-only
// attribute and would leave the file readable.
func TestCredentialsForUnreadableConfigWarns(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "config.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DOCKER_CONFIG", dir)
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials from an unreadable config file")
	}
	if !strings.Contains(logs.String(), "config.json") {
		t.Fatalf("expected a warning naming the unreadable config, got: %s", logs.String())
	}
}

// docs/deploy.md has the operator base64 the credential by hand, so a
// truncated or mangled string is a likely mistake. It must not look identical
// to having configured nothing -- that is a bare 401 with no trace of why.
func TestCredentialsForUndecodableAuthWarns(t *testing.T) {
	writeDockerConfig(t, `{"auths":{"registry.example.com":{"auth":"!!!not-base64!!!"}}}`)
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials from an undecodable auth entry")
	}
	if !strings.Contains(logs.String(), "decodable") {
		t.Fatalf("expected a warning about the undecodable entry, got: %s", logs.String())
	}
}

// Valid base64 that does not contain a colon is the same class of typo.
func TestCredentialsForAuthWithoutColonWarns(t *testing.T) {
	noColon := base64.StdEncoding.EncodeToString([]byte("alice-no-colon"))
	writeDockerConfig(t, fmt.Sprintf(`{"auths":{"registry.example.com":{"auth":%q}}}`, noColon))
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials from an auth entry with no colon")
	}
	if !strings.Contains(logs.String(), "decodable") {
		t.Fatalf("expected a warning about the malformed entry, got: %s", logs.String())
	}
}

// The shape a keychain-backed `docker login` actually leaves behind: an auths
// entry for the host with no "auth" field, next to a global credsStore. The
// operator's config LOOKS like it holds this credential, so runny must say
// why it doesn't rather than pulling anonymously in silence.
func TestCredentialsForKeychainBackedEntryWarns(t *testing.T) {
	writeDockerConfig(t, `{"auths":{"registry.example.com":{}},"credsStore":"osxkeychain"}`)
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials from a helper-backed entry")
	}
	if !strings.Contains(logs.String(), "credential helper") {
		t.Fatalf("expected a warning about the credential helper, got: %s", logs.String())
	}
}

// An explicit per-host helper is an equally clear statement of intent, even
// with no auths entry alongside it.
func TestCredentialsForPerHostHelperWarns(t *testing.T) {
	writeDockerConfig(t, `{"credHelpers":{"registry.example.com":"osxkeychain"}}`)
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials from a per-host helper")
	}
	if !strings.Contains(logs.String(), "credential helper") {
		t.Fatalf("expected a warning about the credential helper, got: %s", logs.String())
	}
}

// A bare global credsStore with no entry for this host is set on most macOS
// machines and says nothing about THIS registry — warning there would fire on
// every public image pulled, and a warning that always fires is one nobody
// reads.
func TestCredentialsForGlobalCredsStoreAloneIsQuiet(t *testing.T) {
	writeDockerConfig(t, `{"auths":{"other.example.com":{}},"credsStore":"osxkeychain"}`)
	logs := captureWarnings(t)

	if _, _, ok := credentialsFor("registry.example.com"); ok {
		t.Fatal("expected no credentials for a host absent from the config")
	}
	if logs.Len() != 0 {
		t.Fatalf("expected no warning for an unrelated global credsStore, got: %s", logs.String())
	}
}

// basicOnlyRegistry answers every request with a Basic challenge until the
// right credentials arrive — a bare Distribution behind htpasswd, which has no
// token endpoint at all.
func basicOnlyRegistry(t *testing.T, wantUser, wantPass string) (*httptest.Server, Ref) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != wantUser || pass != wantPass {
			w.Header().Set("WWW-Authenticate", `Basic realm="Registry Realm"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"layers":[]}`))
	}))
	t.Cleanup(srv.Close)
	host := strings.TrimPrefix(srv.URL, "http://")
	return srv, Ref{Host: host, Name: "test/image", Tag: "latest"}
}

func TestGetSendsCredentialsToBasicRegistry(t *testing.T) {
	_, ref := basicOnlyRegistry(t, "alice", "hunter2")
	auth := base64.StdEncoding.EncodeToString([]byte("alice:hunter2"))
	writeDockerConfig(t, fmt.Sprintf(`{"auths":{%q:{"auth":%q}}}`, ref.Host, auth))

	c := NewClient()
	if _, _, _, err := c.fetchManifest(t.Context(), ref); err != nil {
		t.Fatalf("fetchManifest against a Basic-only registry: %v", err)
	}
}

// requireCredentialHint checks that err tells the operator which credential
// file and key to look at.
func requireCredentialHint(t *testing.T, err error, host string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an authentication error")
	}
	if want := fmt.Sprintf("auths entry keyed exactly %q in %s", host, CredentialConfigPath()); !strings.Contains(err.Error(), want) {
		t.Fatalf("error should contain %q, got: %v", want, err)
	}
}

func TestGetUnauthorizedNamesCredentialFileAndKey(t *testing.T) {
	_, ref := basicOnlyRegistry(t, "alice", "hunter2")
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	_, err := NewClient().Resolve(testCtx(t), ref)
	requireCredentialHint(t, err, ref.Host)
}

// redirectingRegistry starts a registry that responds to GET /v2/ with a Basic
// challenge and redirects every other request to target.
func redirectingRegistry(t *testing.T, target string) Ref {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/" {
			w.Header().Set("WWW-Authenticate", `Basic realm="Registry Realm"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, target, http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	ref := Ref{Host: strings.TrimPrefix(srv.URL, "http://"), Name: "test/image", Tag: "latest"}
	auth := base64.StdEncoding.EncodeToString([]byte("alice:hunter2"))
	writeDockerConfig(t, fmt.Sprintf(`{"auths":{%q:{"auth":%q}}}`, ref.Host, auth))
	return ref
}

func TestClientRefusesPlaintextRedirect(t *testing.T) {
	ref := redirectingRegistry(t, "http://registry.example.com/manifest")

	_, err := NewClient().Resolve(testCtx(t), ref)
	if err == nil {
		t.Fatal("expected an error for the plain HTTP redirect")
	}
	if !strings.Contains(err.Error(), "refusing plain HTTP to registry.example.com") {
		t.Fatalf("error should include the host that the redirect points to, got: %v", err)
	}
}

// Registries redirect blob requests to a CDN on another host. The client must
// follow the redirect without sending the registry's credentials there.
func TestClientAllowsCrossHostHTTPSRedirect(t *testing.T) {
	var gotAuth string
	cdn := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"layers":[]}`))
	}))
	t.Cleanup(cdn.Close)
	ref := redirectingRegistry(t, cdn.URL)

	c := NewClient()
	c.base = httpsOnlyTransport{cdn.Client().Transport} // trusts the CDN's certificate
	if _, err := c.Resolve(testCtx(t), ref); err != nil {
		t.Fatalf("https redirect should be allowed, got: %v", err)
	}
	if gotAuth != "" {
		t.Fatalf("CDN received Authorization %q, want none", gotAuth)
	}
}

// bearerRegistry starts a registry that requires a Bearer token and returns an
// empty manifest. The token function handles requests to the registry's token
// endpoint.
func bearerRegistry(t *testing.T, token http.HandlerFunc) Ref {
	t.Helper()
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("GET /token", token)
	mux.HandleFunc("GET /v2/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer realm=%q,service="fake"`, srv.URL+"/token"))
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"layers":[]}`))
	})
	return Ref{Host: strings.TrimPrefix(srv.URL, "http://"), Name: "test/image", Tag: "latest"}
}

func TestTokenRequestCredentials(t *testing.T) {
	auth := base64.StdEncoding.EncodeToString([]byte("alice:hunter2"))
	for _, c := range []struct {
		name       string
		configured bool
		want       string
	}{
		{"sends configured credentials to the token endpoint", true, "Basic " + auth},
		{"omits the Authorization header without configured credentials", false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			gotAuth := "no token request"
			ref := bearerRegistry(t, func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				_, _ = w.Write([]byte(`{"token":"test-token"}`))
			})
			if c.configured {
				writeDockerConfig(t, fmt.Sprintf(`{"auths":{%q:{"auth":%q}}}`, ref.Host, auth))
			} else {
				t.Setenv("DOCKER_CONFIG", t.TempDir())
			}

			if _, err := NewClient().Resolve(testCtx(t), ref); err != nil {
				t.Fatal(err)
			}
			if gotAuth != c.want {
				t.Fatalf("token request Authorization = %q, want %q", gotAuth, c.want)
			}
		})
	}
}

func TestRejectedTokenRequestNamesCredentialFileAndKey(t *testing.T) {
	ref := bearerRegistry(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "denied", http.StatusUnauthorized)
	})
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	_, err := NewClient().Resolve(testCtx(t), ref)
	requireCredentialHint(t, err, ref.Host)
}

// A registry that can't be reached is a network problem, so the error doesn't
// send the operator to the credential file.
func TestUnreachableRegistryErrorOmitsCredentialHint(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	ref := Ref{Host: strings.TrimPrefix(srv.URL, "http://"), Name: "test/image", Tag: "latest"}
	srv.Close()
	t.Setenv("DOCKER_CONFIG", t.TempDir())

	_, err := NewClient().Resolve(testCtx(t), ref)
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if strings.Contains(err.Error(), "auths entry") {
		t.Fatalf("a connection error should not mention credentials, got: %v", err)
	}
}
