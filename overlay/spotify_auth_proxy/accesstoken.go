package main

// A token endpoint that gives out the access token only. Upstream's /api/v1/token/terraform returns
// the whole OAuth token, the refresh token included; a client that stores responses (a Crossplane
// provider-http Request keeps them in its status) would store a long-lived credential. Same
// Basic authentication as upstream's endpoint (added by the build of
// github.com/milkpirate/spotify-auth-proxy-arm64).

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

func init() {
	http.HandleFunc("/api/v1/token/access", AccessToken)
}

// AccessToken answers with {"access_token", "token_type", "expiry"} of the current login.
func AccessToken(w http.ResponseWriter, r *http.Request) {
	username, password, ok := r.BasicAuth()
	if !ok || username != id || subtle.ConstantTimeCompare([]byte(password), []byte(envCfg.APIKey)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintln(w, "AccessToken: invalid authorization")
		return
	}

	if source == nil {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintln(w, "AccessToken: token not available")
		return
	}

	tok, err := source.Token()
	if err != nil {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprintln(w, "AccessToken: could not retrieve token")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		AccessToken string    `json:"access_token"`
		TokenType   string    `json:"token_type"`
		Expiry      time.Time `json:"expiry"`
	}{tok.AccessToken, tok.Type(), tok.Expiry})
	fmt.Println("Access token retrieved")
}
