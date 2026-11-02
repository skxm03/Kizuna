package pubsub

import (
	"context"
	"fmt"

	"github.com/redis/go-redis/v9"
)

// Pinger defines an interface for connectivity checking.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Client wraps a Redis client for pub/sub and state caching.
type Client struct {
	Rdb *redis.Client
}

// NewClient initializes a connection to Redis.
func NewClient(addr, password string) *Client {
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
		DB:       0,
	})
	return &Client{Rdb: rdb}
}

// Ping checks if Redis is responsive.
func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.Rdb == nil {
		return fmt.Errorf("redis client not initialized")
	}
	return c.Rdb.Ping(ctx).Err()
}

// Close closes the Redis connection.
func (c *Client) Close() error {
	if c != nil && c.Rdb != nil {
		return c.Rdb.Close()
	}
	return nil
}

