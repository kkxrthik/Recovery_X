package notifications

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Severity defines notification urgency levels.
type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

// Notification represents an alert or event message dispatched to subscribers.
type Notification struct {
	ID        string    `json:"id"`
	Topic     string    `json:"topic"`
	Severity  Severity  `json:"severity"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Timestamp time.Time `json:"timestamp"`
}

// Notifier provides an event subscription and notification delivery interface.
type Notifier interface {
	Send(ctx context.Context, n *Notification) error
	Subscribe(ctx context.Context, topic string) (<-chan *Notification, error)
	Unsubscribe(ctx context.Context, topic string, ch <-chan *Notification) error
	Recent(limit int) []*Notification
}

type notifier struct {
	mu     sync.RWMutex
	subs   map[string][]chan *Notification
	recent []*Notification
}

func New() Notifier {
	return &notifier{
		subs: make(map[string][]chan *Notification),
	}
}

func (n *notifier) Send(ctx context.Context, notif *Notification) error {
	if notif == nil {
		return nil
	}
	if notif.ID == "" {
		notif.ID = uuid.NewString()
	}
	if notif.Timestamp.IsZero() {
		notif.Timestamp = time.Now().UTC()
	}
	if notif.Topic == "" {
		notif.Topic = "cluster.events"
	}

	n.mu.Lock()
	n.recent = append([]*Notification{notif}, n.recent...)
	if len(n.recent) > 100 {
		n.recent = n.recent[:100]
	}
	targets := append([]chan *Notification(nil), n.subs[notif.Topic]...)
	targets = append(targets, n.subs["*"]...)
	n.mu.Unlock()

	for _, ch := range targets {
		select {
		case ch <- notif:
		default:
		}
	}
	return nil
}

func (n *notifier) Subscribe(ctx context.Context, topic string) (<-chan *Notification, error) {
	if topic == "" {
		topic = "*"
	}
	ch := make(chan *Notification, 32)
	n.mu.Lock()
	n.subs[topic] = append(n.subs[topic], ch)
	n.mu.Unlock()
	return ch, nil
}

func (n *notifier) Unsubscribe(ctx context.Context, topic string, ch <-chan *Notification) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	list := n.subs[topic]
	for i, c := range list {
		if c == ch {
			n.subs[topic] = append(list[:i], list[i+1:]...)
			close(c)
			break
		}
	}
	return nil
}

func (n *notifier) Recent(limit int) []*Notification {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	n.mu.RLock()
	defer n.mu.RUnlock()
	if len(n.recent) < limit {
		limit = len(n.recent)
	}
	out := make([]*Notification, limit)
	copy(out, n.recent[:limit])
	return out
}
