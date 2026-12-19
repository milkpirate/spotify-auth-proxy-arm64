# spotify-auth-proxy-arm64

arm64 builds of the `spotify_auth_proxy` from
[conradludgate/terraform-provider-spotify](https://github.com/conradludgate/terraform-provider-spotify),
published to this repository's `ghcr.io` namespace. It is the proxy that
[provider-spotify](https://github.com/crossplane-contrib/provider-spotify) needs, deployed with the
[`spotify-auth-proxy` Helm chart](https://github.com/tampakrap/helm-charts/tree/main/charts/spotify-auth-proxy).

Upstream's image `ghcr.io/conradludgate/spotify-auth-proxy` is `linux/amd64` only (checked for
`main` and `0.2.6`/`latest`; its `docker.yml` sets no `platforms`). This repository holds
**no application code**: [`build.yml`](.github/workflows/build.yml) checks upstream out at a tag,
adds [`overlay/`](overlay) (the token store), applies [`patches/token-secret.patch`](patches/token-secret.patch) and builds
`spotify_auth_proxy/Dockerfile` for `linux/arm64`, natively on a hosted arm64 runner.

## The patch

Upstream's proxy keeps the Spotify login in memory only, so every restart needs a new login in the
browser. The patch keeps it in a Kubernetes Secret. It is kept small on purpose, so a new upstream
release is unlikely to break it: the code is in a new file,
[`overlay/spotify_auth_proxy/tokenstore.go`](overlay/spotify_auth_proxy/tokenstore.go) (standard
library plus the `oauth2` package upstream already uses), copied into the checkout by the build
(`tokenstore.go`, `loginhint.go` and `accesstoken.go`), and
[`patches/token-secret.patch`](patches/token-secret.patch) changes upstream's files in three places only:

- `main.go`: a call `restoreLogin()` before the HTTP handlers are set up, and `persistLogin(token)`
  after a login (2 lines);
- `Dockerfile`: `COPY main.go .` becomes `COPY *.go ./`, so the new file is built.


- `SPOTIFY_PROXY_TOKEN_SECRET=<name>`: the Secret, in the pod's own namespace, key `token` (JSON of
  the OAuth token). Unset: upstream's behaviour, unchanged.
- At start the token is read from it ("Restored the saved login" in the log); after a login, and
  whenever Spotify rotates the refresh token, it is written back.
- The Secret is created by the proxy on the first login if it is missing (a `get` of a missing Secret
  just means "no saved login"). The pod's service account needs `get` and `patch` on that one Secret
  (`Role` with `resourceNames`) and `create` on `secrets`: Kubernetes RBAC cannot limit `create` to a
  name, so that is a separate rule without `resourceNames` (it lets the proxy create any Secret of its
  namespace, nothing more).
- A missing permission or API error is logged and does not stop the proxy.
- While there is no working login (none saved yet, or a refresh fails), the proxy puts annotations on
  that Secret, and removes them after a login: `spotify-auth-proxy.local/login-reason`, `login-url`
  (the Auth URL with the one-time token of this start) and `port-forward` (the kubectl command; its
  Service name is `SPOTIFY_PROXY_SERVICE`, default `spotify-auth-proxy`). This needs only the
  `patch` permission above.
- `GET /api/v1/token/access` (same Basic authentication as upstream's token endpoint) answers with
  `access_token`, `token_type` and `expiry` only. Upstream's `/api/v1/token/terraform` also returns the
  refresh token, which a client that stores responses would then store. Added by
  [`accesstoken.go`](overlay/spotify_auth_proxy/accesstoken.go), registered in its `init()`, so
  `main.go` stays as it is.

The patch applies to upstream `v0.2.7`; the build fails if a newer tag changes the lines it touches.

- Weekly (Monday 04:41 UTC) for the latest upstream `vX.Y.Z` tag; nothing happens if that version is
  already published. By hand: Actions, "Build arm64", `ref` for a given tag, `force` to rebuild.
- Result: `ghcr.io/<owner>/<repo>/spotify-auth-proxy:<version>-<patch revision>`: upstream's tag
  without the `v` plus `PATCH_REVISION` from `build.yml` (`v0.2.7` gives `0.2.7-2`). Bump the
  revision when the patch changes.
- Upstream has a `v0.2.7` tag but never published an image for it; this builds it.

## One-time set-up

1. Create the repository on GitHub (public, so arm64 runners are free) and push.
2. After the first run, make the package public (Packages, the package, settings, visibility),
   or the cluster needs a pull secret for `ghcr.io`.

## Using it

Override the image in the Helm chart's values:

```yaml
image:
  repository: ghcr.io/<owner>/spotify-auth-proxy-arm64/spotify-auth-proxy
  tag: "0.2.7-2"
```

and set `SPOTIFY_PROXY_TOKEN_SECRET` (the chart has no value for extra environment variables).

## Not verified

The build has not been run, and the patch has not run against a real cluster: its token read and
write were tested only against a fake Kubernetes API (`httptest`, TLS, merge-patch), and it builds
and vets with Go 1.25 (upstream's Dockerfile uses 1.16; the patch only uses calls from Go 1.16 or
earlier, not built with 1.16 here). Upstream's Dockerfile uses `golang:1.16-alpine` and `alpine:latest`,
both of which have arm64 variants as far as I know, but the first run shows it. Upstream's
Dockerfile uses `ENTRYPOINT [".local/bin/spotify_auth_proxy"]` relative to the workdir; that is
unchanged here.
