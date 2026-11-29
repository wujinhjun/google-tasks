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
	"sync"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/google"
	"google.golang.org/api/option"
	"google.golang.org/api/tasks/v1"
)

const (
	clientFile = "client.json"
	tokenFile  = "token.json"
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
		return saveToken(c.dir, token)
	}
}

func (c credentials) service(ctx context.Context) (*tasks.Service, error) {
	data, err := os.ReadFile(filepath.Join(c.dir, tokenFile))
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

	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.oauthClient())
	source := &savedTokenSource{
		source: c.config.TokenSource(ctx, &token),
		token:  token,
		dir:    c.dir,
	}
	client := oauth2.NewClient(ctx, source)
	client.Timeout = 30 * time.Second
	return tasks.NewService(ctx, option.WithHTTPClient(client))
}

type savedTokenSource struct {
	mu     sync.Mutex
	source oauth2.TokenSource
	token  oauth2.Token
	dir    string
}

func (s *savedTokenSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	token, err := s.source.Token()
	if err != nil {
		return nil, fmt.Errorf("refresh Google OAuth token: %w", err)
	}
	persisted := *token
	if persisted.RefreshToken == "" && s.token.RefreshToken != "" {
		persisted.RefreshToken = s.token.RefreshToken
	}
	if persisted.AccessToken != s.token.AccessToken || persisted.RefreshToken != s.token.RefreshToken || !persisted.Expiry.Equal(s.token.Expiry) {
		if err := saveToken(s.dir, &persisted); err != nil {
			return nil, fmt.Errorf("save refreshed Google OAuth token: %w", err)
		}
		s.token = persisted
	}
	return &persisted, nil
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
