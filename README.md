# Terraform provider for Upbound

Manage Upbound package repositories, teams, robots, team memberships and repository permissions with Terraform or OpenTofu.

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
| `upbound_repository` | Package repository visibility and Marketplace publishing settings |
| `upbound_team` | Organization team |
| `upbound_robot` | Robot account metadata |
| `upbound_robot_team_membership` | One robot-to-team relationship |
| `upbound_repository_permission` | One team's permission on a package repository |

Import existing objects before applying configuration that adopts them. Relationship resources own only their declared membership or permission. Schema documentation describes each import identifier and the attributes that require replacement.

## Verification

The test suite exercises provider behavior through local HTTP fixtures and the Terraform protocol. Live verification requires a separately supplied management credential and an explicit existing repository. The opt-in live test imports and reads that repository without creating, updating or deleting it. Passing fixture tests does not establish live Upbound compatibility.
