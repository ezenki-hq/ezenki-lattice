package data

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"sync"

	"gorm.io/gorm"
)

// Notification is a database wake-up signal. Reconnected indicates that a
// listener was re-established and consumers should immediately poll.
type Notification struct {
	Topic       string
	Payload     string
	Reconnected bool
}

type Subscription interface {
	Notifications() <-chan Notification
	Close() error
}

var notificationTopic = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,62}$`)

// Notify sends a transactional PostgreSQL wake-up. SQLite intentionally uses
// polling, so its notification operation is a successful no-op.
func Notify(db *gorm.DB, topic, payload string) error {
	if db == nil || db.Dialector == nil {
		return fmt.Errorf("notification requires a configured database")
	}
	if !notificationTopic.MatchString(topic) {
		return fmt.Errorf("invalid notification topic")
	}
	if len(payload) > 7900 {
		return fmt.Errorf("notification payload exceeds 7900 bytes")
	}
	switch db.Dialector.Name() {
	case "postgres":
		return db.Exec("SELECT pg_notify(?, ?)", topic, payload).Error
	case "sqlite":
		return nil
	default:
		return fmt.Errorf("notifications unsupported for database %q", db.Dialector.Name())
	}
}

// Listen subscribes to PostgreSQL notifications using a connection borrowed
// from the configured GORM pool. It reconnects with backoff and coalesces wakes.
func Listen(ctx context.Context, db *gorm.DB, topic string) (Subscription, error) {
	if db == nil || db.Dialector == nil {
		return nil, fmt.Errorf("notification listener requires a configured database")
	}
	if !notificationTopic.MatchString(topic) {
		return nil, fmt.Errorf("invalid notification topic")
	}
	if db.Dialector.Name() != "postgres" {
		return nil, fmt.Errorf("%w: LISTEN is unavailable for %s", ErrUnsupportedCapability, db.Dialector.Name())
	}
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	listenCtx, cancel := context.WithCancel(ctx)
	sub := &pgSubscription{ctx: listenCtx, cancel: cancel, topic: topic, pool: pool, wake: make(chan Notification, 1), done: make(chan struct{})}
	go sub.run()
	return sub, nil
}

type pgSubscription struct {
	ctx    context.Context
	topic  string
	pool   *sql.DB
	wake   chan Notification
	done   chan struct{}
	cancel context.CancelFunc
	once   sync.Once
}

func (s *pgSubscription) Notifications() <-chan Notification { return s.wake }
func (s *pgSubscription) Close() error                       { s.once.Do(func() { close(s.done); s.cancel() }); return nil }
