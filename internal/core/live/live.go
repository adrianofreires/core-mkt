// Package live tells the open pages that something changed, so that they ask for it at once instead of at
// their next look (EM-63). What travels never says what changed: the page asks with the policies of the
// person, as always. It is a courtesy, and nothing depends on it: without it a page is up to date in 30
// seconds.
package live

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const channel = "core_live"

// ToMember is the topic of the notices of one person. The other topics are the IDs of the modules.
func ToMember(membershipID string) string { return "member/" + membershipID }

// Tell says that something changed in some topics of an agency. PostgreSQL sends it when the transaction ends,
// or never when it fails.
func Tell(ctx context.Context, tx *sql.Tx, tenantID string, topics ...string) error {
	for _, topic := range topics {
		if _, err := tx.ExecContext(ctx, `SELECT pg_notify($1, $2)`, channel, tenantID+" "+topic); err != nil {
			return fmt.Errorf("live: tell: %w", err)
		}
	}

	return nil
}

// Hub hears the database once for each server, and tells every page that listens.
type Hub struct {
	mu        sync.Mutex
	listeners map[*Listener]struct{}
	stop      context.CancelFunc
}

// Listener receives the topics of one page. Changes that come together arrive once.
type Listener struct {
	hub    *Hub
	topics map[string]string // By what the database sends.
	mu     sync.Mutex
	fresh  map[string]bool
	wake   chan struct{}
}

// Listen starts to hear some topics of an agency, until Close.
func (h *Hub) Listen(db *sql.DB, tenantID string, topics ...string) *Listener {
	l := &Listener{hub: h, topics: map[string]string{}, fresh: map[string]bool{}, wake: make(chan struct{}, 1)}
	for _, topic := range topics {
		l.topics[tenantID+" "+topic] = topic
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.listeners == nil {
		h.listeners = map[*Listener]struct{}{}
	}
	h.listeners[l] = struct{}{}
	if h.stop == nil { // The connection is open only while some page listens.
		ctx, cancel := context.WithCancel(context.Background())
		h.stop = cancel
		go h.hear(ctx, db)
	}

	return l
}

// Close stops hearing.
func (l *Listener) Close() {
	l.hub.mu.Lock()
	defer l.hub.mu.Unlock()
	delete(l.hub.listeners, l)
	if len(l.hub.listeners) == 0 && l.hub.stop != nil {
		l.hub.stop()
		l.hub.stop = nil
	}
}

// Wake receives when there is something in Fresh.
func (l *Listener) Wake() <-chan struct{} { return l.wake }

// Fresh returns the topics that changed since the last call.
func (l *Listener) Fresh() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	topics := []string{}
	for topic := range l.fresh {
		topics = append(topics, topic)
	}
	clear(l.fresh)

	return topics
}

func (l *Listener) tell(topic string) {
	l.mu.Lock()
	l.fresh[topic] = true
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default: // It has not read the one before yet.
	}
}

func (h *Hub) spread(payload string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for l := range h.listeners {
		if topic, ok := l.topics[payload]; ok {
			l.tell(topic)
		}
	}
}

// everything tells every page about all of its topics, because nobody knows what happened while the connection
// was down.
func (h *Hub) everything() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for l := range h.listeners {
		for _, topic := range l.topics {
			l.tell(topic)
		}
	}
}

func (h *Hub) hear(ctx context.Context, db *sql.DB) {
	for again := false; ctx.Err() == nil; again = true {
		if err := h.connect(ctx, db, again); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "The instant updates lost the database. The pages still look every 30 seconds.", "error", err)
			select {
			case <-ctx.Done():
			case <-time.After(10 * time.Second):
			}
		}
	}
}

func (h *Hub) connect(ctx context.Context, db *sql.DB, again bool) error {
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	return conn.Raw(func(driver any) error {
		listening, ok := driver.(interface{ Conn() *pgx.Conn }) // The framework wraps the connection of pgx.
		if !ok {
			return fmt.Errorf("live: %T does not listen", driver)
		}
		pg := listening.Conn()
		// Nobody else may use a connection that listens, so it does not go back to the others.
		defer func() { _ = pg.Close(context.WithoutCancel(ctx)) }()
		if _, err := pg.Exec(ctx, "LISTEN "+channel); err != nil {
			return err
		}
		if again {
			h.everything()
		}
		for {
			notification, err := pg.WaitForNotification(ctx)
			if err != nil {
				return err
			}
			h.spread(strings.TrimSpace(notification.Payload))
		}
	})
}
