# spotify-auth-proxy-arm64

arm64 builds of the `spotify_auth_proxy` from
[conradludgate/terraform-provider-spotify](https://github.com/conradludgate/terraform-provider-spotify),
published to this repository's `ghcr.io` namespace. It is the proxy that
[provider-spotify](https://github.com/crossplane-contrib/provider-spotify) needs, deployed with the
[`spotify-auth-proxy` Helm chart](https://github.com/tampakrap/helm-charts/tree/main/charts/spotify-auth-proxy).

Upstream's image `ghcr.io/conradludgate/spotify-auth-proxy` is `linux/amd64` only (checked for
`main` and `0.2.6`/`latest`; its `docker.yml` sets no `platforms`). This repository holds
**no application code**: [`build.yml`](.github/workflows/build.yml) checks upstream out at a tag and
builds `spotify_auth_proxy/Dockerfile` for `linux/arm64`, natively on a hosted arm64 runner.

- Weekly (Monday 04:41 UTC) for the latest upstream `vX.Y.Z` tag; nothing happens if that version is
  already published. By hand: Actions, "Build arm64", `ref` for a given tag, `force` to rebuild.
- Result: `ghcr.io/<owner>/<repo>/spotify-auth-proxy:<version>`, upstream's tag without the `v`
  (`v0.2.7` gives `0.2.7`), like upstream's own image tags.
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
  tag: "0.2.7"
```

## Not verified

The build has not been run. Upstream's Dockerfile uses `golang:1.16-alpine` and `alpine:latest`,
both of which have arm64 variants as far as I know, but the first run shows it. Upstream's
Dockerfile uses `ENTRYPOINT [".local/bin/spotify_auth_proxy"]` relative to the workdir; that is
unchanged here.
