# Share sessions across HTTP and gRPC

Clients can switch transports during a login, so both use the same database sessions, token rotation and immediate revocation checks. Use a single authentication implementation with Argon2id passwords, HS256 access tokens and opaque refresh tokens. Redis tracks revoked sessions. If a required revocation or rate-limit check cannot run, return HTTP 503 or gRPC UNAVAILABLE, even when the token signature is valid.

This favors immediate revocation over availability. Independent public operations remain available during an outage.

A Redis restart can lose deny-list entries. Check Redis first and require an active session in the authoritative database before granting access. Rotate refresh tokens atomically and retain enough digest history to recognize reuse. Concurrent presentations of the same token revoke the session after the first rotation, so clients must coordinate refreshes.
