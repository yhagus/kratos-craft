# Declare access on Protobuf methods

Declare public, authenticated or permission-based access through custom Protobuf method options to keep HTTP and gRPC policies aligned. Deny undeclared operations by default. Define permissions in source and manage roles in the database, protecting system roles.

Read current grants from authoritative storage when enforcing permissions. This adds request-time work but lets administrators remove access immediately without waiting for a token to expire.
