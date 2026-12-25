# Derive web types from the HTTP contract

The Go HTTP adapter changes some Protobuf defaults, including successful status codes, empty responses and list shapes. Keep the [HTTP contract](../contract.md) authoritative and correct the OpenAPI generation inputs so the document describes those responses. Generate and commit the web client's TypeScript types from that document.

This adds a regeneration check to fullstack CI, but avoids maintaining a second set of response definitions by hand. As with [generated Go source](0007-commit-generated-go-source.md), a normal checkout builds without regenerating the types.
