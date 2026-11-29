package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
)

func TestLoadCredentialsFromDir(t *testing.T) {
	t.Run("valid desktop client forces google endpoint", func(t *testing.T) {
		dir := t.TempDir()
		raw := `{
			"installed": {
				"client_id": "test-client-id.apps.googleusercontent.com",
				"client_secret": "test-secret",
				"auth_uri": "https://evil.example/auth",
				"token_uri": "https://evil.example/token",
				"redirect_uris": ["http://localhost"]
			}
		}`
		if err := os.WriteFile(filepath.Join(dir, clientFile), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		creds, err := loadCredentialsFromDir(dir)
		if err != nil {
			t.Fatalf("loadCredentialsFromDir: %v", err)
		}
		if creds.config.ClientID != "test-client-id.apps.googleusercontent.com" {
			t.Fatalf("unexpected client ID: %q", creds.config.ClientID)
		}
		if creds.config.Endpoint != google.Endpoint {
			t.Fatalf("endpoint was not forced to google.Endpoint: %+v", creds.config.Endpoint)
		}
	})

	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "missing file", wantErr: "read Google OAuth Desktop app credentials"},
		{name: "invalid json", content: "{bad", wantErr: "parse Google OAuth client"},
		{name: "web client rejected", content: `{"web":{"client_id":"id","client_secret":"sec","auth_uri":"https://a","token_uri":"https://b"}}`, wantErr: "Desktop app"},
		{name: "null installed rejected", content: `{"installed":null}`, wantErr: "Desktop app"},
		{name: "missing secret rejected", content: `{"installed":{"client_id":"id","auth_uri":"https://a","token_uri":"https://b","redirect_uris":["http://localhost"]}}`, wantErr: "client credentials"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.content != "" {
				if err := os.WriteFile(filepath.Join(dir, clientFile), []byte(tc.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := loadCredentialsFromDir(dir)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestSaveTokenAndPermissions(t *testing.T) {
	dir := t.TempDir()
	first := &oauth2.Token{
		AccessToken:  "access-1",
		RefreshToken: "refresh-1",
		TokenType:    "Bearer",
		Expiry:       time.Now().Add(time.Hour).UTC().Truncate(time.Second),
	}
	if err := saveToken(dir, first); err != nil {
		t.Fatalf("saveToken first: %v", err)
	}

	path := filepath.Join(dir, tokenFile)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat token: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("token permissions = %o, want 0600", perm)
	}

	second := &oauth2.Token{
		AccessToken:  "access-2",
		RefreshToken: "refresh-1",
		TokenType:    "Bearer",
		Expiry:       first.Expiry.Add(time.Hour),
	}
	if err := saveToken(dir, second); err != nil {
		t.Fatalf("saveToken overwrite: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got oauth2.Token
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.AccessToken != "access-2" || got.RefreshToken != "refresh-1" {
		t.Fatalf("unexpected saved token: %+v", got)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != tokenFile {
		t.Fatalf("unexpected leftover files in dir: %v", entries)
	}
}

func TestSavedTokenSource(t *testing.T) {
	expired := time.Now().Add(-time.Minute).UTC().Truncate(time.Second)
	fresh := time.Now().Add(time.Hour).UTC().Truncate(time.Second)

	t.Run("returns valid in-memory token without refreshing", func(t *testing.T) {
		called := false
		src := &savedTokenSource{
			dir:   t.TempDir(),
			token: oauth2.Token{AccessToken: "valid", RefreshToken: "ref", Expiry: fresh},
			refresh: func(*oauth2.Token) (*oauth2.Token, error) {
				called = true
				return nil, errors.New("should not refresh")
			},
		}
		got, err := src.Token()
		if err != nil || got.AccessToken != "valid" {
			t.Fatalf("Token = (%+v, %v)", got, err)
		}
		if called {
			t.Fatal("refresh should not be called for a valid token")
		}
	})

	t.Run("persists refreshed token and preserves refresh token when omitted", func(t *testing.T) {
		dir := t.TempDir()
		src := &savedTokenSource{
			dir:   dir,
			token: oauth2.Token{AccessToken: "old", RefreshToken: "keep-refresh", Expiry: expired},
			refresh: func(current *oauth2.Token) (*oauth2.Token, error) {
				if current.RefreshToken != "keep-refresh" {
					t.Fatalf("unexpected refresh token input: %q", current.RefreshToken)
				}
				return &oauth2.Token{AccessToken: "new", Expiry: fresh}, nil
			},
		}
		got, err := src.Token()
		if err != nil {
			t.Fatalf("Token: %v", err)
		}
		if got.AccessToken != "new" || got.RefreshToken != "keep-refresh" {
			t.Fatalf("unexpected token: %+v", got)
		}
		saved, err := readToken(dir)
		if err != nil {
			t.Fatalf("readToken: %v", err)
		}
		if saved.AccessToken != "new" || saved.RefreshToken != "keep-refresh" {
			t.Fatalf("unexpected disk token: %+v", saved)
		}
	})

	t.Run("adopts valid disk token refreshed by another process without overwriting", func(t *testing.T) {
		dir := t.TempDir()
		diskToken := &oauth2.Token{AccessToken: "from-other-process", RefreshToken: "new-ref", Expiry: fresh}
		if err := saveToken(dir, diskToken); err != nil {
			t.Fatal(err)
		}

		called := false
		src := &savedTokenSource{
			dir:   dir,
			token: oauth2.Token{AccessToken: "stale", RefreshToken: "old-ref", Expiry: expired},
			refresh: func(*oauth2.Token) (*oauth2.Token, error) {
				called = true
				return nil, errors.New("should not call refresh when disk token is valid")
			},
		}
		got, err := src.Token()
		if err != nil {
			t.Fatalf("Token: %v", err)
		}
		if called {
			t.Fatal("refresh was called even though disk token was already valid")
		}
		if got.AccessToken != "from-other-process" || got.RefreshToken != "new-ref" {
			t.Fatalf("got = %+v, want disk token", got)
		}
	})

	t.Run("uses newer disk refresh token if present when both access tokens are expired", func(t *testing.T) {
		dir := t.TempDir()
		if err := saveToken(dir, &oauth2.Token{AccessToken: "disk-old", RefreshToken: "disk-refresh", Expiry: expired}); err != nil {
			t.Fatal(err)
		}
		var usedRefresh string
		src := &savedTokenSource{
			dir:   dir,
			token: oauth2.Token{AccessToken: "mem-old", RefreshToken: "mem-refresh", Expiry: expired},
			refresh: func(current *oauth2.Token) (*oauth2.Token, error) {
				usedRefresh = current.RefreshToken
				return &oauth2.Token{AccessToken: "refreshed", Expiry: fresh}, nil
			},
		}
		got, err := src.Token()
		if err != nil {
			t.Fatalf("Token: %v", err)
		}
		if usedRefresh != "disk-refresh" || got.RefreshToken != "disk-refresh" {
			t.Fatalf("usedRefresh=%q, got=%+v", usedRefresh, got)
		}
	})

	t.Run("serializes concurrent refreshes across separate token sources via file lock", func(t *testing.T) {
		dir := t.TempDir()
		initial := oauth2.Token{AccessToken: "stale", RefreshToken: "ref-1", Expiry: expired}
		if err := saveToken(dir, &initial); err != nil {
			t.Fatal(err)
		}

		var refreshCount atomic.Int32
		makeSource := func() *savedTokenSource {
			return &savedTokenSource{
				dir:   dir,
				token: initial,
				refresh: func(*oauth2.Token) (*oauth2.Token, error) {
					refreshCount.Add(1)
					time.Sleep(30 * time.Millisecond)
					return &oauth2.Token{AccessToken: "shared-fresh", RefreshToken: "ref-1", Expiry: fresh}, nil
				},
			}
		}

		const workers = 4
		var wg sync.WaitGroup
		results := make(chan string, workers)
		errs := make(chan error, workers)
		for range workers {
			src := makeSource()
			wg.Add(1)
			go func() {
				defer wg.Done()
				tok, err := src.Token()
				if err != nil {
					errs <- err
					return
				}
				results <- tok.AccessToken
			}()
		}
		wg.Wait()
		close(results)
		close(errs)

		for err := range errs {
			t.Fatalf("unexpected concurrent Token error: %v", err)
		}
		for tok := range results {
			if tok != "shared-fresh" {
				t.Fatalf("access token = %q, want shared-fresh", tok)
			}
		}
		if got := refreshCount.Load(); got != 1 {
			t.Fatalf("refresh count = %d, want 1", got)
		}
	})

	t.Run("formats invalid_grant with actionable re-login hint", func(t *testing.T) {
		for name, refreshErr := range map[string]error{
			"RetrieveError": &oauth2.RetrieveError{ErrorCode: "invalid_grant", ErrorDescription: "Token has been expired or revoked."},
			"wrapped text":  errors.New(`oauth2: "invalid_grant" "expired"`),
		} {
			t.Run(name, func(t *testing.T) {
				src := &savedTokenSource{
					dir:   t.TempDir(),
					token: oauth2.Token{AccessToken: "old", RefreshToken: "ref", Expiry: expired},
					refresh: func(*oauth2.Token) (*oauth2.Token, error) {
						return nil, refreshErr
					},
				}
				_, err := src.Token()
				if err == nil || !strings.Contains(err.Error(), "run gtasks login to re-authorize") {
					t.Fatalf("err = %v, want re-authorize hint", err)
				}
			})
		}
	})

	t.Run("propagates generic refresh error", func(t *testing.T) {
		src := &savedTokenSource{
			dir:   t.TempDir(),
			token: oauth2.Token{AccessToken: "old", RefreshToken: "ref", Expiry: expired},
			refresh: func(*oauth2.Token) (*oauth2.Token, error) {
				return nil, errors.New("network timeout")
			},
		}
		if _, err := src.Token(); err == nil || !strings.Contains(err.Error(), "refresh Google OAuth token") {
			t.Fatalf("err = %v, want refresh error", err)
		}
	})
}

func TestCredentialsServiceErrors(t *testing.T) {
	dir := t.TempDir()
	creds := credentials{
		config: &oauth2.Config{ClientID: "id", ClientSecret: "sec", Endpoint: google.Endpoint},
		dir:    dir,
	}

	if _, err := creds.service(context.Background()); err == nil || !strings.Contains(err.Error(), "run gtasks login") {
		t.Fatalf("missing token err = %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, tokenFile), []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.service(context.Background()); err == nil || !strings.Contains(err.Error(), "parse Google OAuth token") {
		t.Fatalf("bad json err = %v", err)
	}

	if err := os.WriteFile(filepath.Join(dir, tokenFile), []byte(`{"access_token":"only"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := creds.service(context.Background()); err == nil || !strings.Contains(err.Error(), "missing Google refresh token") {
		t.Fatalf("missing refresh token err = %v", err)
	}
}

func TestLoginFlow(t *testing.T) {
	t.Run("happy path rejects bad state then exchanges code with PKCE", func(t *testing.T) {
		var gotVerifier, gotCode string
		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			gotCode = r.FormValue("code")
			gotVerifier = r.FormValue("code_verifier")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok-123","refresh_token":"ref-456","token_type":"Bearer","expires_in":3600}`))
		}))
		defer tokenServer.Close()

		dir := t.TempDir()
		var stderr bytes.Buffer
		creds := credentials{
			config: &oauth2.Config{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				Endpoint: oauth2.Endpoint{
					AuthURL:  tokenServer.URL + "/auth",
					TokenURL: tokenServer.URL + "/token",
				},
			},
			dir:        dir,
			stderr:     &stderr,
			httpClient: tokenServer.Client(),
			openURL: func(rawURL string) error {
				go func() {
					parsed, err := url.Parse(rawURL)
					if err != nil {
						return
					}
					q := parsed.Query()
					redirect := q.Get("redirect_uri")
					state := q.Get("state")
					client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}

					// First send an invalid state; callback should reject with 400 and keep listening.
					resp, err := client.Get(redirect + "?state=wrong&code=bad")
					if err == nil {
						_ = resp.Body.Close()
					}
					// Then send valid state and authorization code.
					resp, err = client.Get(redirect + "?state=" + url.QueryEscape(state) + "&code=good-code")
					if err == nil {
						_ = resp.Body.Close()
					}
				}()
				return nil
			},
		}

		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := creds.login(ctx); err != nil {
			t.Fatalf("login: %v", err)
		}
		if gotCode != "good-code" {
			t.Fatalf("exchanged code = %q, want good-code", gotCode)
		}
		if gotVerifier == "" {
			t.Fatal("expected PKCE code_verifier to be sent")
		}
		if !strings.Contains(stderr.String(), "Open this URL to authorize gtasks:") {
			t.Fatalf("expected auth URL on stderr, got %q", stderr.String())
		}
		saved, err := readToken(dir)
		if err != nil {
			t.Fatalf("token.json not saved: %v", err)
		}
		if saved.AccessToken != "tok-123" || saved.RefreshToken != "ref-456" {
			t.Fatalf("unexpected saved token: %+v", saved)
		}
	})

	t.Run("oauth denial returns error", func(t *testing.T) {
		dir := t.TempDir()
		statusCh := make(chan int, 1)
		creds := credentials{
			config: &oauth2.Config{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				Endpoint:     google.Endpoint,
			},
			dir:    dir,
			stderr: &bytes.Buffer{},
			openURL: func(rawURL string) error {
				go func() {
					parsed, _ := url.Parse(rawURL)
					q := parsed.Query()
					client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
					resp, err := client.Get(q.Get("redirect_uri") + "?state=" + url.QueryEscape(q.Get("state")) + "&error=access_denied")
					if err == nil {
						statusCh <- resp.StatusCode
						_ = resp.Body.Close()
					}
				}()
				return nil
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := creds.login(ctx)
		if err == nil || !strings.Contains(err.Error(), "access_denied") {
			t.Fatalf("err = %v, want access_denied", err)
		}
		select {
		case statusCode := <-statusCh:
			if statusCode != http.StatusBadRequest {
				t.Fatalf("callback status = %d, want 400", statusCode)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for callback HTTP status")
		}
	})

	t.Run("missing refresh token returns error", func(t *testing.T) {
		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"tok-only","token_type":"Bearer","expires_in":3600}`))
		}))
		defer tokenServer.Close()

		creds := credentials{
			config: &oauth2.Config{
				ClientID:     "client-id",
				ClientSecret: "client-secret",
				Endpoint: oauth2.Endpoint{
					AuthURL:  tokenServer.URL + "/auth",
					TokenURL: tokenServer.URL + "/token",
				},
			},
			dir:        t.TempDir(),
			stderr:     &bytes.Buffer{},
			httpClient: tokenServer.Client(),
			openURL: func(rawURL string) error {
				go func() {
					parsed, _ := url.Parse(rawURL)
					q := parsed.Query()
					client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}}
					resp, err := client.Get(q.Get("redirect_uri") + "?state=" + url.QueryEscape(q.Get("state")) + "&code=abc")
					if err == nil {
						_ = resp.Body.Close()
					}
				}()
				return nil
			},
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		err := creds.login(ctx)
		if err == nil || !strings.Contains(err.Error(), "no refresh token") {
			t.Fatalf("err = %v, want no refresh token error", err)
		}
	})
}
