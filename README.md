# alternera-cli

`alternera` is the command-line client for [Alternera](https://github.com/10e-ab/alternera),
an HTTP proxy and API gateway. It talks to an installation's HTTP API: it moves
configuration from one installation to another (a test setup to production, say)
and scripts a setup. Each installation it talks to is a *context*: a name for its
URL, an API key and a default tenant, kept in `~/.config/alternera/config.yaml`.
That file is the client's only state, so the installation may be on the same
machine or across the network.

The client and the installation share a version: `alternera version` shows both
and warns when they differ, since neither keeps compatibility with another
version. Install the client whose version matches your installation.

## Install

With Go 1.27 or later:

```bash
go install github.com/10e-ab/alternera-cli/cmd/alternera@latest
```

Pin a version to match an installation, `@v0.9.0` for 0.9.0.

On macOS, with Homebrew (a cask, which Homebrew on Linux does not install):

```bash
brew install --cask 10e-ab/tap/alternera
```

Or download a binary for macOS, Linux or Windows (amd64 and arm64) from the
[releases page](https://github.com/10e-ab/alternera-cli/releases); each release
lists the archives' SHA-256 sums in `checksums.txt`.

## Use

```bash
alternera context add test --url https://proxy-test.example.com
alternera login --email ops@example.com --for-tenant acme
alternera --context test export -O acme.zip
alternera --context prod import acme.zip
```

Single records move the same way. `pipelines`, `tests`, `recipes`, `schemas`,
`apis`, `specs`, `requests`, `systems` and `people` each have `list`, `get`,
`export` and `import`, and take a name or an id:

```bash
alternera pipelines list
alternera pipelines export orders-to-erp -O orders.yaml
alternera --context prod pipelines import orders.yaml
```

A script that keeps two installs in step asks for what changed, and `call`
reaches the routes no other command has:

```bash
alternera specs list --updated-since 2026-12-24T08:00:00Z -o json
alternera call GET '/tasks/search?open=true' -o json
```

For a CI job, `ALTERNERA_URL`, `ALTERNERA_TOKEN` and `ALTERNERA_TENANT` take the
place of a context. `alternera --help` lists every command; the user guide's page
[The command-line client](https://github.com/10e-ab/alternera/blob/main/docs/user/cli.md),
also served by every installation at `/docs/cli`, covers contexts, signing in,
moving configuration, the record commands and the exit codes.

## Build and test

```bash
go build ./cmd/alternera
go vet ./...
go test ./...
```

A release build sets the version with
`-ldflags "-X github.com/10e-ab/alternera-cli/internal/client.Version=0.9.0"`;
a plain build reports `dev` and skips the version check.

Releases are cut by pushing a `vX.Y.Z` tag: [GoReleaser](https://goreleaser.com)
builds the binaries, publishes the GitHub release and updates the formula in
[`10e-ab/homebrew-tap`](https://github.com/10e-ab/homebrew-tap). Try the
configuration locally with `goreleaser release --snapshot --clean`.

## Licence

Apache License 2.0; see [LICENSE](LICENSE) and [NOTICE](NOTICE). Alternera itself,
the server this client talks to, is under the Elastic License 2.0.
