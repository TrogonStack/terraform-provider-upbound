---
name: terraform-provider-dev
description: Implement and test Upbound administration resources with Terraform Plugin Framework.
---

# Terraform provider development

Use `internal/provider` for Terraform schema and state behavior, and `internal/upbound` for the HTTP API contract, pagination and session authentication. Every API request must carry Terraform's context. Create requests are never retried automatically.

Define resource models with framework types, distinguish null from unknown, and reject unresolved provider credentials without authenticating. Never expose token values, session cookies, request URLs or arbitrary API response bodies in diagnostics. Sensitive schema flags hide display output; they do not encrypt Terraform state.

Use computed IDs with `UseStateForUnknown`. Mark immutable identity and visibility attributes with `RequiresReplace` only where the verified API has no update. Read must refresh observed values and remove missing objects from state only for a verified not-found response. Permission errors and failed pagination are errors, never empty inventories. Import must preserve existing object identity and reconstruct every required attribute available from the API.

Keep relationship ownership narrow: one membership or repository grant must preserve unrelated relationships. Robot metadata resources must never create or return publishing token values.

Drive tests through provider configuration or Terraform protocol methods using an owned HTTP fixture. Cover a successful second unchanged plan, import, remote drift, deletion, authorization failures and credential redaction. Live service tests remain explicitly gated and require a disposable scope. Regenerate schema documentation and update examples after schema changes.

Use the official Plugin Framework references for [resource lifecycle](https://developer.hashicorp.com/terraform/plugin/framework/resources), [provider configuration](https://developer.hashicorp.com/terraform/plugin/framework/providers/configure), [import](https://developer.hashicorp.com/terraform/plugin/framework/resources/import) and [acceptance testing](https://developer.hashicorp.com/terraform/plugin/framework/acctests).
