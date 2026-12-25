# kratos-craft v1

This document describes the v1 API baseline. The [project setup design](project-setup.md) records the later additions: the Fullstack project type, unit tests, the Project Guide and the migration command.

A developer runs one Go executable to create a standalone Kratos v3 backend with authentication, users, roles, permissions, sessions and queued email. Existing create-nest-kit clients retain their HTTP integration. The developer owns the resulting source. The installer has no runtime role.

## What the installer generates

| Choice | Default | Alternatives |
| --- | --- | --- |
| Transport | HTTP and gRPC | HTTP only |
| Persistence | PostgreSQL with GORM | PostgreSQL with sqlc, MySQL with GORM or sqlc, MongoDB with its official driver |
| Pattern | Standard use cases | CQRS with separate commands and queries |
| Layout | Layer-first | Feature-first |
| Development | Local Go with containerized dependencies | Containerized application and dependencies |
| CI | GitHub Actions when no provider is inferred | GitLab CI/CD or none |
| Email verification and browser CSRF | Both enabled | Each independently disabled at runtime |

The first four choices produce 40 application combinations. Development mode and CI increase rendering coverage to 240. Runtime toggles are exercised on generated applications. The [installer specification](installer.md) covers the wizard, automation, safety, ownership and distribution.

## Application boundaries

- One modular backend runs as a combined server, API only or worker only. It uses explicit constructor injection. The HTTP-only option still uses Protobuf definitions.
- Business code owns repository and transaction interfaces. Persistence implementations map database models to domain entities. Services map domain entities to transport messages. See [persistence](adr/0005-isolate-persistence-behind-business-interfaces.md) and [layout](adr/0008-name-types-in-their-package-context.md).
- Use explicit versioned migrations and repeatable seeds. The [runtime conventions](generated-project.md) specify configuration, security, jobs, observability, local development and tooling.
- Keep [HTTP v1](contract.md) aligned with the [pinned baseline](compatibility.md). Verify [gRPC v1](grpc-contract.md) against the same use cases. HTTP adapters preserve public JSON shapes and status codes.

## Acceptance scenarios

1. A dry run leaves the target unchanged. Conflicting layers fail before writes. Cancellation preserves existing files. Fresh installs generate independent secrets, and a second run preserves the local environment.
2. A generated checkout builds without kratos-craft or regeneration tools. Pinned regeneration reproduces all committed artifacts.
3. After Redis loses its deny-list, a revoked session still fails. An unavailable required security check returns 503 or UNAVAILABLE. Simultaneous refreshes trigger strict reuse detection.
4. Removing a permission takes effect on the next protected operation. A session revoked through one transport fails on the other.
5. A committed registration survives a queue outage with its delivery intent intact. Recovery dispatches the event. Workers skip completed, expired and superseded events. SMTP acceptance followed by a crash can still result in duplicate mail.
6. Verify all supported application combinations before release. Ship checksummed binaries and MIT-licensed starter code with attribution.

## Delivery

The [implementation plan](implementation.md) covers the original API milestones and [acceptance checks for project setup](implementation.md#project-setup-implementation). Verify each milestone before enabling more choices. The [glossary](../GLOSSARY.md) defines project terms and the [decision records](adr/) explain architectural trade-offs.
