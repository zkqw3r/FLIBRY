package database

import (
	"context"
	"net"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Connect establishes a connection pool to the PostgreSQL database.
func Connect(host, port, user, password, dbname, sslmode string) (*pgxpool.Pool, error) {
	dsn := url.URL{Scheme: "postgres", User: url.UserPassword(user, password), Host: net.JoinHostPort(host, port), Path: "/" + dbname, RawQuery: url.Values{"sslmode": {sslmode}}.Encode()}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn.String())
	if err != nil {
		return nil, err
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel2()

	if err := pool.Ping(ctx2); err != nil {
		pool.Close()
		return nil, err
	}

	return pool, nil
}
