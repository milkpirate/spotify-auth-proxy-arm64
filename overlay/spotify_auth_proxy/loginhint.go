package main

// Tells whoever looks at the token Secret that a login is needed, and how to do it: annotations
// on that Secret (added by the build of github.com/milkpirate/spotify-auth-proxy-arm64; the
// service account's patch permission on the Secret is all it needs). Set while there is no
// working login, removed again by a login. Names are under annotationPrefix:
//
//	login-reason   why (no saved login yet, or the saved one no longer works)
//	login-url      the URL to open, with the one-time token of this start
//	port-forward   the kubectl command that makes the URL reachable (localhost base URI only)

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sync"
)

const annotationPrefix = "spotify-auth-proxy.local/"

var (
	hintMu sync.Mutex
	hinted bool
)

// loginURL is the Auth URL upstream prints at start.
func loginURL() string {
	u := url.URL{}
	if envCfg != nil && envCfg.BaseURL != nil {
		u = *envCfg.BaseURL
	}
	u.Path = path.Join(u.Path, "authorize")
	u.RawQuery = url.Values{"token": {token}}.Encode()
	return u.String()
}

func setLoginHint(reason string) {
	if tokenSecret() == "" {
		return
	}
	hintMu.Lock()
	defer hintMu.Unlock()
	if hinted {
		return
	}
	annotations := map[string]interface{}{
		annotationPrefix + "login-reason": reason,
		annotationPrefix + "login-url":    loginURL(),
	}
	if cmd := portForwardCommand(); cmd != "" {
		annotations[annotationPrefix+"port-forward"] = cmd
	}
	if err := patchAnnotations(annotations); err != nil {
		fmt.Println("Could not note on the secret that a login is needed:", err)
		return
	}
	hinted = true
}

func clearLoginHint() {
	if tokenSecret() == "" {
		return
	}
	hintMu.Lock()
	defer hintMu.Unlock()
	// null removes an annotation in a merge patch; also done when none was set by this process,
	// to remove one left by an earlier start.
	err := patchAnnotations(map[string]interface{}{
		annotationPrefix + "login-reason": nil,
		annotationPrefix + "login-url":    nil,
		annotationPrefix + "port-forward": nil,
	})
	if err != nil {
		fmt.Println("Could not remove the login note from the secret:", err)
		return
	}
	hinted = false
}

func patchAnnotations(annotations map[string]interface{}) error {
	body, err := json.Marshal(map[string]interface{}{"metadata": map[string]interface{}{"annotations": annotations}})
	if err != nil {
		return err
	}
	res, err := kubeRequest(http.MethodPatch, false, body)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("patching the secret: %s", res.Status)
	}
	return nil
}
