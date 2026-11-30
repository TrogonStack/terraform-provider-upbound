# terraform-provider-upbound

**A template Terraform provider.** It ships an empty provider configuration, a retrying HTTP client, and no resources or data sources yet. It builds, lints, and tests green out of the box, and is meant to be copied, not used directly.

**Resources are added one at a time, as they are needed.** This template exists so a new provider repository starts from working tooling (mise tasks, CI, release automation, linting) instead of from a blank directory.

## Provider configuration

```hcl
provider "upbound" {}
```

## Resources

None yet.

## Using this template

To start a new provider from this template:

1. Create the new repository from this template.
2. Rename `example` to the new provider's name everywhere it appears: the Go module path in `go.mod` and every import of it, the registry address in `main.go`, the provider type name and schema description in `internal/provider/provider.go`, the `provider-name` passed to `tfplugindocs` in `mise.toml`, `package-name` in `.github/release-please-config.json`, the example in `examples/provider/provider.tf`, and every mention of `terraform-provider-upbound` in this file and `AGENTS.md`.
3. Set the custom `metadata.category` record in the root `terraform-registry-manifest.json`, then select the same category when publishing in the Terraform Registry; this metadata does not update the Registry category automatically.
4. Replace this README's description, the provider configuration example, and the "Resources" section as resources are added.
5. Run `mise trust && mise run build` and confirm it is still green before the first commit.
