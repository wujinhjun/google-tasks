package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"
	"google.golang.org/api/tasks/v1"
)

const (
	clientFile    = "client.json"
	tokenFile     = "token.json"
	tokenLockFile = "token.lock"
)

type credentials struct {
	config     *oauth2.Config
	dir        string
	openURL    func(string) error
	stderr     io.Writer
	httpClient *http.Client
}

func loadCredentials() (credentials, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return credentials{}, err
	}
	return loadCredentialsFromDir(filepath.Join(dir, "gtasks"))
}

func loadCredentialsFromDir(dir string) (credentials, error) {
	path := filepath.Join(dir, clientFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return credentials{}, fmt.Errorf("read Google OAuth Desktop app credentials at %s: %w", path, err)
	}
	var desktop struct {
		Installed json.RawMessage `json:"installed"`
	}
	if err := json.Unmarshal(data, &desktop); err != nil {
		return credentials{}, fmt.Errorf("parse Google OAuth client: %w", err)
	}
	if len(desktop.Installed) == 0 || string(desktop.Installed) == "null" {
		return credentials{}, errors.New("expected a Google OAuth Desktop app client JSON")
	}
	config, err := google.ConfigFromJSON(data, tasks.TasksScope)
	if err != nil {
		return credentials{}, fmt.Errorf("parse Google OAuth client: %w", err)
	}
	if config.ClientID == "" || config.ClientSecret == "" {
		return credentials{}, errors.New("expected Google OAuth client credentials")
	}
	config.Endpoint = google.Endpoint
	return credentials{
		config:  config,
		dir:     dir,
		openURL: openBrowser,
		stderr:  os.Stderr,
	}, nil
}

func openBrowser(url string) error {
	if runtime.GOOS != "darwin" {
		return nil
	}
	return exec.Command("open", url).Start()
}

func (c credentials) errWriter() io.Writer {
	if c.stderr != nil {
		return c.stderr
	}
	return os.Stderr
}

func (c credentials) oauthClient() *http.Client {
	if c.httpClient != nil {
		return c.httpClient
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c credentials) login(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}

	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	config := *c.config
	config.RedirectURL = "http://" + listener.Addr().String() + "/callback"

	type result struct {
		code string
		err  error
	}
	callback := make(chan result, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid OAuth state.", http.StatusBadRequest)
			return
		}
		response := result{code: query.Get("code")}
		if problem := query.Get("error"); problem != "" {
			response.err = fmt.Errorf("Google authorization: %s", problem)
		} else if response.code == "" {
			response.err = errors.New("Google authorization returned no code")
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if response.err != nil {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintln(w, "Authorization failed. Return to gtasks for details.")
		} else {
			fmt.Fprintln(w, "Authorization received. You can close this tab and return to gtasks.")
		}
		select {
		case callback <- response:
		default:
		}
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	defer func() {
		shutdown, stop := context.WithTimeout(context.Background(), time.Second)
		defer stop()
		if server.Shutdown(shutdown) != nil {
			_ = server.Close()
		}
	}()

	url := config.AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"), oauth2.S256ChallengeOption(verifier))
	fmt.Fprintln(c.errWriter(), "Open this URL to authorize gtasks:", url)
	if c.openURL != nil {
		_ = c.openURL(url)
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case err := <-serveErr:
		return err
	case response := <-callback:
		if response.err != nil {
			return response.err
		}
		exchangeCtx := context.WithValue(ctx, oauth2.HTTPClient, c.oauthClient())
		token, err := config.Exchange(exchangeCtx, response.code, oauth2.VerifierOption(verifier))
		if err != nil {
			return fmt.Errorf("exchange Google authorization code: %w", err)
		}
		if token.RefreshToken == "" {
			return errors.New("Google returned no refresh token")
		}
		return withTokenLock(c.dir, func() error {
			return saveToken(c.dir, token)
		})
	}
}

func (c credentials) service(ctx context.Context) (*tasks.Service, error) {
	token, err := readToken(c.dir)
	if err != nil {
		return nil, err
	}

	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.oauthClient())
	source := &savedTokenSource{
		dir:   c.dir,
		token: *token,
		refresh: func(current *oauth2.Token) (*oauth2.Token, error) {
			return c.config.TokenSource(ctx, current).Token()
		},
	}
	client := oauth2.NewClient(ctx, source)
	client.Timeout = 30 * time.Second
	return tasks.NewService(ctx, option.WithHTTPClient(client))
}

func readToken(dir string) (*oauth2.Token, error) {
	data, err := os.ReadFile(filepath.Join(dir, tokenFile))
	if err != nil {
		return nil, fmt.Errorf("read Google OAuth token (run gtasks login): %w", err)
	}
	var token oauth2.Token
	if err := json.Unmarshal(data, &token); err != nil {
		return nil, fmt.Errorf("parse Google OAuth token (run gtasks login): %w", err)
	}
	if token.RefreshToken == "" {
		return nil, errors.New("missing Google refresh token; run gtasks login")
	}
	return &token, nil
}

type savedTokenSource struct {
	mu      sync.Mutex
	dir     string
	token   oauth2.Token
	refresh func(*oauth2.Token) (*oauth2.Token, error)
}

func (s *savedTokenSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.token.Valid() {
		cp := s.token
		return &cp, nil
	}

	var result oauth2.Token
	err := withTokenLock(s.dir, func() error {
		base := s.token
		if diskToken, err := readToken(s.dir); err == nil {
			if diskToken.Valid() {
				s.token = *diskToken
				result = *diskToken
				return nil
			}
			base = *diskToken
		}

		refreshed, err := s.refresh(&base)
		if err != nil {
			return formatTokenRefreshError(err)
		}
		persisted := *refreshed
		if persisted.RefreshToken == "" && base.RefreshToken != "" {
			persisted.RefreshToken = base.RefreshToken
		}
		if err := saveToken(s.dir, &persisted); err != nil {
			return fmt.Errorf("save refreshed Google OAuth token: %w", err)
		}
		s.token = persisted
		result = persisted
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func formatTokenRefreshError(err error) error {
	var retrieveErr *oauth2.RetrieveError
	if (errors.As(err, &retrieveErr) && strings.EqualFold(retrieveErr.ErrorCode, "invalid_grant")) ||
		strings.Contains(strings.ToLower(err.Error()), "invalid_grant") {
		return fmt.Errorf("Google OAuth token expired or revoked; run gtasks login to re-authorize: %w", err)
	}
	return fmt.Errorf("refresh Google OAuth token: %w", err)
}

func withTokenLock(dir string, fn func() error) error {
	lockPath := filepath.Join(dir, tokenLockFile)
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open token lock file: %w", err)
	}
	defer func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}()
	if err := syscall.Flock(int(lockFile.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock token file: %w", err)
	}
	return fn()
}

func saveToken(dir string, token *oauth2.Token) error {
	file, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return err
	}
	tmpPath := file.Name()
	renamed := false
	defer func() {
		if !renamed {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if err := json.NewEncoder(file).Encode(token); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, filepath.Join(dir, tokenFile)); err != nil {
		return err
	}
	renamed = true
	return nil
}
