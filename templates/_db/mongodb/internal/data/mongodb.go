package data

import (
	"context"
	"crypto/tls"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"

	"example.com/starter/internal/conf"
)

// operationTimeout bounds every database call whose context has no earlier
// deadline, so an unresponsive server fails requests instead of stalling them.
const operationTimeout = 10 * time.Second

// disconnectTimeout bounds closing the connection pool at shutdown.
const disconnectTimeout = 5 * time.Second

// tlsModes maps DB_SSLMODE, named after PostgreSQL's sslmode, to the
// client's TLS settings; nil disables TLS.
var tlsModes = map[string]*tls.Config{
	"disable": nil,
	// Encrypted but unverified, like PostgreSQL's require.
	"require":     {InsecureSkipVerify: true},
	"verify-full": {},
}

// Database is a connection pool to the configured MongoDB database.
type Database struct {
	client *mongo.Client
	db     *mongo.Database
}

// Open returns a pool for the configured database without contacting it.
// It connects directly to DB_ADDR, which must accept writes: the primary of
// a replica set, whose transactions the stores rely on, or a mongos router.
func Open(cfg *conf.Config) (*Database, error) {
	tlsConfig, ok := tlsModes[cfg.DbSslmode]
	if !ok {
		return nil, errors.New("invalid database configuration")
	}
	opts := options.Client().
		SetHosts([]string{cfg.DbAddr}).
		SetDirect(true).
		SetTimeout(operationTimeout).
		SetWriteConcern(writeconcern.Majority())
	if tlsConfig != nil {
		opts.SetTLSConfig(tlsConfig.Clone())
	}
	if cfg.DbUser != "" {
		opts.SetAuth(options.Credential{Username: cfg.DbUser, Password: cfg.DbPassword})
	}
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, errors.New("invalid database configuration")
	}
	return &Database{client: client, db: client.Database(cfg.DbName)}, nil
}

// PingContext reports whether the server accepts writes.
func (d *Database) PingContext(ctx context.Context) error {
	return d.client.Ping(ctx, readpref.Primary())
}

// Close waits for in-use connections, up to a deadline, then closes the pool.
func (d *Database) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), disconnectTimeout)
	defer cancel()
	return d.client.Disconnect(ctx)
}

// Mongo returns the underlying database, for migrations and test fixtures.
func (d *Database) Mongo() *mongo.Database {
	return d.db
}
