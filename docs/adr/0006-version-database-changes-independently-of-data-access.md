# Version database changes independently of data access

GORM and sqlc share explicit Goose SQL migrations for each relational database so the access choice cannot change the schema. MongoDB uses versioned Go migrations with recorded history. All projects expose make targets `db-migrate`, `db-rollback`, `db-status` and `db-seed`, with repeatable seeding of system roles, permissions and an initial administrator.
