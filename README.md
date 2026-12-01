# Terraform provider for Upbound

Manage Upbound organizations, human memberships, package repositories, teams, robots and repository permissions with Terraform or OpenTofu.

## Configuration

Load an Upbound organization administrator's personal access token into `UPBOUND_TOKEN` through your secret-management workflow, then configure the provider:

```hcl
terraform {
  required_providers {
    upbound = {
      source = "TrogonStack/upbound"
    }
  }
}

provider "upbound" {}
```

Publishing robot tokens grant package registry access. Management authentication uses a personal access token whose authority follows its user account. Provider credentials are supplied separately from resources; robot resources manage metadata and do not generate publishing tokens.

## Resources

| Resource | Managed object |
|---|---|
| `upbound_organization` | Organization identity and display name |
| `upbound_organization_member` | An accepted human member and their organization role; import required |
| `upbound_team_member` | One human-to-team relationship and its role |
| `upbound_repository` | Package repository visibility and Marketplace publishing settings |
| `upbound_team` | Organization team |
| `upbound_robot` | Robot account metadata |
| `upbound_robot_team_membership` | One robot-to-team relationship |
| `upbound_repository_permission` | One team's permission on a package repository |

Organization members must accept their Upbound invitation before their membership can be imported. This provider does not send invitations or create human accounts. Use `prevent_destroy` on adopted organizations and owner memberships. Organization billing and subscription settings stay outside these resources.

Import existing objects before applying configuration that adopts them. Relationship resources own only their declared membership or permission. Schema documentation describes each import identifier and the attributes that require replacement.

## Verification

The test suite exercises provider behavior through local HTTP fixtures, the Terraform protocol, and pinned Terraform and OpenTofu CLIs. Passing fixture tests does not establish live Upbound compatibility.

Live verification requires a separately supplied management credential and explicit scope. The repository import/read test uses `UPBOUND_LIVE_ORGANIZATION` and `UPBOUND_LIVE_REPOSITORY`. Disposable lifecycle tests additionally require `UPBOUND_LIVE_MUTATIONS=1`; they create temporary repositories, teams, robots and access relationships, then remove the objects created by that run. Supply credentials through `UPBOUND_TOKEN` in the process environment. Run the opt-in checks with `mise run test:live`.

`TestLive_TemporaryRepositoryAndRobotLifecycle` verifies a disposable public, unlisted repository and robot metadata independently. It checks create, import, read, an unchanged plan and deletion, preserving existing teams and access relationships. This test does not establish live team, membership or permission CRUD coverage.

With `UPBOUND_TOKEN` and `UPBOUND_LIVE_ORGANIZATION` supplied through the process environment, select that scope explicitly:

```sh
TF_ACC=1 UPBOUND_LIVE_MUTATIONS=1 mise exec -- go test ./internal/provider \
  -run '^TestLive_TemporaryRepositoryAndRobotLifecycle$' -v -count=1 -timeout 20m
```

The read-only organization import check uses an existing organization and accepted member. Set
`TF_ACC=1`, `UPBOUND_LIVE_ORGANIZATION`, `UPBOUND_LIVE_ORGANIZATION_ID`,
`UPBOUND_LIVE_USER_ID`, and `UPBOUND_TOKEN`, then run:

```sh
mise exec -- go test ./internal/provider -run '^TestLive_ExistingOrganizationImportRead$' -v -count=1
```

This check imports and refreshes the selected objects without creating, updating or deleting them.

## Release verification

After release identity onboarding and secret sync, verify the Releaser App and GPG signer while
release automation is still disabled:

```sh
gh workflow run release.yaml --repo TrogonStack/terraform-provider-upbound --ref main -f mode=verify
```

Manual dispatch defaults to `verify`. Verification signs and checks a local proof without creating
a tag, release or upload. An explicit `mode=release` request still requires
`RELEASE_AUTOMATION_ENABLED=true`; enabled pushes to `main` retain the normal release workflow.
