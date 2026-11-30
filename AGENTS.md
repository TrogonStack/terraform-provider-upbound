# Terraform provider development

Load `.agents/skills/terraform-provider-dev/SKILL.md` before changing Terraform resources or provider configuration.

Terraform schemas, imports and reconciliation live in `internal/provider`. The management API client and session authentication live in `internal/upbound`. Resources receive the same `*upbound.Client` through `Configure`; each resource carries its organization explicitly.

Run `mise run test`, `mise run lint`, and `mise run docs` before submitting changes. Test create, read, drift, import and delete through the Terraform protocol against an owned HTTP fixture. Live tests require an explicitly supplied management credential and disposable objects; do not confuse fixture tests with live service acceptance.

Credentials must not appear in resource state or diagnostics. Keep publishing robot tokens separate from the organization-admin management token. Changes to API errors, authentication, imports or immutable attributes need focused regression coverage.

Release automation stays disabled until repository onboarding is complete. Release Please uses the shared action and a repository-scoped GitHub App token; signing reads Secret Manager through a separate federated identity. CI must not read 1Password directly.
