# Isolate persistence behind business interfaces

The same use cases must work with PostgreSQL or MySQL through GORM (default) or sqlc, and with MongoDB through its official Go driver. The business layer owns repository interfaces and transaction boundaries so a use case can make several writes atomically without importing a database library. The data layer implements those interfaces.

Keep Protobuf messages, domain entities and persistence models separate with explicit mappings. Generate UUIDv7 identifiers in Go before writing and expose them as strings across all databases.

Repository interfaces describe the operations their consumers need. For example, a session repository can revoke other sessions without exposing arbitrary updates. Do not generate a generic CRUD base repository. Implementations may share database utilities.
