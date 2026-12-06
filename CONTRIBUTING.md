# Contributing

## Prerequisites

- [mise](https://mise.jdx.dev), which pins the Go, `golangci-lint`, GoReleaser, and `tfplugindocs` versions used by CI

Install the toolchain with `mise install`. Every command below runs through `mise` so local runs match CI.

## Development

```bash
mise run build      # full CI pipeline: download, lint, test, tidy, docs, diff
mise run test       # go test -count=1 -cover -skip TestLive ./...
mise run test:live  # live tests against a real API
mise run lint       # golangci-lint run --fix ./...
mise run docs       # regenerate docs/ from schema descriptions
```

`mise run build` is what CI runs on every pull request, including the `git diff --exit-code` check, so run it before pushing.

## Testing

Unit and protocol tests run against owned HTTP fixtures. The API client's session, error, pagination and relationship behavior live in `internal/upbound`; Terraform schemas, imports, configuration and reconciliation live in `internal/provider`.

```sh
mise exec -- go test ./internal/provider -run TestProvider -count=1
mise exec -- go test ./internal/upbound -count=1
```

The opt-in `TestLive_RepositoryImportRead` test requires `UPBOUND_TOKEN`, `UPBOUND_LIVE_ORGANIZATION` and `UPBOUND_LIVE_REPOSITORY`. It calls only import and read through the Terraform protocol, using the default management API endpoint. It never creates, updates or deletes the selected repository, and it does not run Terraform acceptance cleanup. Load the credential through your secret-management workflow and run `mise run test:live`. Never put credentials or session values in test output or Terraform resource state.

## Code layout

Resources use `resource_<name>.go` and corresponding test files in `internal/provider`. Register every constructor in `Resources()` in `provider.go`. The shared management client is injected as `*upbound.Client`. Each resource specifies its organization explicitly.

The HTTP transport in `retry.go` retries connection errors, HTTP 429 and 5xx except 501, honors `Retry-After`, and bounds each attempt to 90 seconds. POST is never automatically retried because a failed response can follow a successful create.

## Commits

Commits follow [Conventional Commits](https://www.conventionalcommits.org) and require a [DCO](https://developercertificate.org) sign-off, except release commits that the release GitHub App creates:

```bash
git commit -s -m "fix(client): retry 503 responses on idempotent methods only"
```

The commit type determines the next version, so it is worth getting right.

## Releases

[release-please](https://github.com/googleapis/release-please) reads the conventional commits merged into `main` and maintains an open release pull request with the computed version bump and changelog entries. Merging that pull request tags the release and publishes the provider archives, plus a GPG-signed checksum file, via [GoReleaser](https://goreleaser.com). No release happens without that pull request being merged.

Each release carries the assets the provider registry protocol expects: one zip per platform, a `SHA256SUMS` file, a detached GPG signature over it, and `terraform-provider-upbound_<version>_manifest.json` built from `terraform-registry-manifest.json` at the repository root. That manifest declares plugin protocol 6, which `providerserver.Serve` uses because `main.go` leaves `ProtocolVersion` unset. Registries assume protocol 5.0 when the manifest is missing, so a release without it installs and then fails to load.

## Release setup

The repository starts with release automation disabled. Manage the following configuration before setting the repository variable `RELEASE_AUTOMATION_ENABLED` to `true`:

| Environment | Required variables |
|---|---|
| `github-app-releaser` | `RELEASER_PROJECT_ID`, `RELEASER_WORKLOAD_IDENTITY_PROVIDER`, `RELEASER_PRIVATE_KEY_SECRET`, `RELEASER_APP_CLIENT_ID` |
| `release-signing` | `RELEASE_SIGNING_PROJECT_ID`, `RELEASE_SIGNING_WORKLOAD_IDENTITY_PROVIDER`, `RELEASE_SIGNING_PRIVATE_KEY_SECRET`, `RELEASE_SIGNING_FINGERPRINT` |

Configure separate federated readers for the reviewed release jobs and existing secret containers. Release Please uses the shared TrogonStack action and a repository-scoped GitHub App token. GoReleaser loads its private signing key from Google Secret Manager and imports it into an owned temporary keyring that is removed after publication. The fingerprint is public configuration. The workflow does not load credentials from 1Password.

Secret version creation, federation changes and registry enrollment are managed outside this repository. Complete that onboarding and verify the resulting access before enabling automation. Merging ordinary feature changes does not create a release; a release pull request must be reviewed and merged separately.
