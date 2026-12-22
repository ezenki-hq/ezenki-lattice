package data

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
)

func (s *pgSubscription) run() {
	defer close(s.wake)
	backoff := 100 * time.Millisecond
	for {
		if s.stopped() {
			return
		}
		conn, err := s.pool.Conn(s.ctx)
		if err != nil {
			if !s.pause(backoff) {
				return
			}
			backoff = min(backoff*2, 5*time.Second)
			continue
		}
		rawErr := conn.Raw(func(driverConn any) error {
			pgConn, ok := driverConn.(*stdlib.Conn)
			if !ok {
				return fmt.Errorf("Data PostgreSQL listener requires pgx stdlib, got %T", driverConn)
			}
			pg := pgConn.Conn()
			if _, err := pg.Exec(s.ctx, "LISTEN "+s.topic); err != nil {
				return err
			}
			s.send(Notification{Topic: s.topic, Reconnected: true})
			backoff = 100 * time.Millisecond
			for {
				n, err := pg.WaitForNotification(s.ctx)
				if err != nil {
					return err
				}
				if n != nil {
					s.send(Notification{Topic: n.Channel, Payload: n.Payload})
				}
			}
		})
		// LISTEN state must not leak to a future sql.Conn borrower.
		cleanupCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = conn.Raw(func(driverConn any) error {
			if pgConn, ok := driverConn.(*stdlib.Conn); ok {
				_, err := pgConn.Conn().Exec(cleanupCtx, "UNLISTEN "+s.topic)
				return err
			}
			return nil
		})
		cancel()
		_ = conn.Close()
		if s.stopped() {
			return
		}
		if rawErr != nil && !s.pause(backoff) {
			return
		}
		backoff = min(backoff*2, 5*time.Second)
	}
}
func (s *pgSubscription) send(n Notification) {
	select {
	case s.wake <- n:
	default:
		select {
		case <-s.wake:
		default:
		}
		select {
		case s.wake <- n:
		default:
		}
	}
}
func (s *pgSubscription) stopped() bool {
	select {
	case <-s.done:
		return true
	case <-s.ctx.Done():
		return true
	default:
		return false
	}
}
func (s *pgSubscription) pause(d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-s.done:
		return false
	case <-s.ctx.Done():
		return false
	}
}
