package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	config *oauth2.Config
	dir    string
}

func loadCredentials() (credentials, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return credentials{}, err
	}
	dir = filepath.Join(dir, "gtasks")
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
	return credentials{config: config, dir: dir}, nil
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
		if query.Get("state") != state {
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
		fmt.Fprintln(w, "Authorization response received. Return to gtasks.")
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
	fmt.Fprintln(os.Stderr, "Open this URL to authorize gtasks:", url)
	switch runtime.GOOS {
	case "darwin":
		_ = exec.CommandContext(ctx, "open", url).Run()
	case "linux":
		_ = exec.CommandContext(ctx, "xdg-open", url).Run()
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
		token, err := config.Exchange(ctx, response.code, oauth2.VerifierOption(verifier))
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

	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: 30 * time.Second})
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
	if token.AccessToken != s.token.AccessToken || token.RefreshToken != s.token.RefreshToken || !token.Expiry.Equal(s.token.Expiry) {
		if err := saveToken(s.dir, token); err != nil {
			return nil, fmt.Errorf("save refreshed Google OAuth token: %w", err)
		}
		s.token = *token
	}
	return token, nil
}

func saveToken(dir string, token *oauth2.Token) error {
	file, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := json.NewEncoder(file).Encode(token); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(dir, tokenFile))
}
