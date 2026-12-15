# Preserve the create-nest-kit HTTP contract

Existing clients should be able to switch backends without changing their HTTP integration. Every combo must preserve the paths, payloads, status codes, pagination, authentication behavior and errors defined in create-nest-kit's docs/contract.md. We will use Protobuf-first Kratos services and adapt their HTTP representation wherever framework defaults would break compatibility.

Every supported combo must compile, pass tests, start and satisfy the contract before release.
