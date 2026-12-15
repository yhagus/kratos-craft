# Keep pattern, layout and database choices independent

Developers can choose Standard or CQRS with either layer-first or feature-first organization because grouping files and separating reads from writes solve different problems. Each pairing must work with PostgreSQL, MySQL and MongoDB in both transport modes. Defaults are Standard, layer-first and PostgreSQL.

These choices already yield 24 combinations. To limit the verification cost, all projects use Redis for caching, rate limiting and jobs, SMTP for mail, and Docker Compose with Mailpit for local dependencies.
