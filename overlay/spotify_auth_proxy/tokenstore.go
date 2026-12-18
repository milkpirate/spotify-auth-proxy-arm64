package main

// Keeps the Spotify login across restarts (added to upstream by the build of
// github.com/milkpirate/spotify-auth-proxy-arm64; upstream keeps it in memory only).
//
// With SPOTIFY_PROXY_TOKEN_SECRET set, the token is kept in the key "token" of that Secret, in the
// pod's own namespace, through the Kubernetes API with the pod's service account (no client
// library). The Secret must exist; the service account needs get and patch on it.

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

var saDir = "/var/run/secrets/kubernetes.io/serviceaccount"

// Right after the pod starts the network to the API server may not be ready yet ("no route to
// host"), so loading is tried again for a while.
var (
	restoreAttempts = 10
	restoreDelay    = 3 * time.Second
)

// permanentError is one that trying again does not help with: not in a cluster, or the API server
// answers 4xx (no such Secret, no permission).
type permanentError struct{ error }

func tokenSecret() string { return os.Getenv("SPOTIFY_PROXY_TOKEN_SECRET") }

// printPortForwardHint prints, right below upstream's "Auth URL:" line, the kubectl command that
// makes that URL reachable. Only when running in a cluster and the base URI points at localhost
// (otherwise the URL is reachable some other way). The Service name is not known to the pod:
// SPOTIFY_PROXY_SERVICE, default "spotify-auth-proxy" (the Helm chart's name).
func printPortForwardHint() {
	ns, err := os.ReadFile(saDir + "/namespace")
	if err != nil || envCfg == nil || envCfg.BaseURL == nil {
		return
	}
	if h := envCfg.BaseURL.Hostname(); h != "localhost" && h != "127.0.0.1" {
		return
	}
	svc := os.Getenv("SPOTIFY_PROXY_SERVICE")
	if svc == "" {
		svc = "spotify-auth-proxy"
	}
	local := envCfg.BaseURL.Port()
	if local == "" {
		local = "80"
	}
	fmt.Printf("To log in, run this on your machine, then open the Auth URL above:\n  kubectl -n %s port-forward svc/%s %s:27228\n",
		strings.TrimSpace(string(ns)), svc, local)
}

// restoreLogin makes the saved login, if there is one, the token source.
func restoreLogin() {
	printPortForwardHint()
	if tokenSecret() == "" {
		return
	}
	var tok *oauth2.Token
	var err error
	for i := 1; ; i++ {
		tok, err = loadToken()
		var permanent permanentError
		if err == nil || errors.As(err, &permanent) || i >= restoreAttempts {
			break
		}
		fmt.Printf("Could not load the saved login (attempt %d of %d): %v\n", i, restoreAttempts, err)
		time.Sleep(restoreDelay)
	}
	if err != nil {
		fmt.Println("Could not load the saved login:", err)
		return
	}
	if tok != nil {
		source = &savingSource{src: config.TokenSource(context.Background(), tok), saved: tok.RefreshToken}
		fmt.Println("Restored the saved login")
	}
}

// persistLogin saves a new login and keeps saving the token source's refreshed tokens.
func persistLogin(tok *oauth2.Token) {
	if tokenSecret() == "" {
		return
	}
	if err := saveToken(tok); err != nil {
		fmt.Println("Could not save the login:", err)
		return
	}
	source = &savingSource{src: source, saved: tok.RefreshToken}
}

func kubeRequest(method string, body []byte) (*http.Response, error) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	ns, err := os.ReadFile(saDir + "/namespace")
	if host == "" || err != nil {
		return nil, permanentError{fmt.Errorf("not running in a cluster")}
	}
	ca, err := os.ReadFile(saDir + "/ca.crt")
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	// The token file is rotated by the kubelet: read it every time.
	sa, err := os.ReadFile(saDir + "/token")
	if err != nil {
		return nil, err
	}
	u := fmt.Sprintf("https://%s/api/v1/namespaces/%s/secrets/%s",
		net.JoinHostPort(host, port), strings.TrimSpace(string(ns)), tokenSecret())
	req, err := http.NewRequest(method, u, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(sa)))
	if method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/merge-patch+json")
	}
	client := &http.Client{
		Timeout:   10 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}},
	}
	return client.Do(req)
}

// loadToken returns the saved token, or nil if the Secret has none yet.
func loadToken() (*oauth2.Token, error) {
	res, err := kubeRequest(http.MethodGet, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		err := fmt.Errorf("reading the secret: %s", res.Status)
		if res.StatusCode < 500 {
			return nil, permanentError{err}
		}
		return nil, err
	}
	var secret struct {
		Data map[string][]byte `json:"data"`
	}
	if err := json.NewDecoder(res.Body).Decode(&secret); err != nil {
		return nil, err
	}
	data := secret.Data["token"]
	if len(data) == 0 {
		return nil, nil
	}
	tok := new(oauth2.Token)
	if err := json.Unmarshal(data, tok); err != nil {
		return nil, err
	}
	return tok, nil
}

func saveToken(tok *oauth2.Token) error {
	data, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	// []byte values are base64 in JSON, as the Secret's data wants.
	body, err := json.Marshal(map[string]map[string][]byte{"data": {"token": data}})
	if err != nil {
		return err
	}
	res, err := kubeRequest(http.MethodPatch, body)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("writing the secret: %s", res.Status)
	}
	return nil
}

// savingSource saves the token whenever Spotify hands out a new refresh token.
type savingSource struct {
	src   oauth2.TokenSource
	mu    sync.Mutex
	saved string
}

func (s *savingSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tok, err := s.src.Token()
	if err != nil {
		return nil, err
	}
	if tok.RefreshToken != s.saved {
		if err := saveToken(tok); err != nil {
			fmt.Println("Could not save the login:", err)
		} else {
			s.saved = tok.RefreshToken
		}
	}
	return tok, nil
}
