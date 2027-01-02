// Package bus is the message bus between NoEMR services. Services see only the
// types here; pkg/bus/kafka implements them and pkg/bus/provider opens the
// transport named by BUS_PROVIDER. Another transport implements Publisher and
// Subscriber with the same delivery guarantees (tests/integration/bus_test.go).
//
// Delivery is at least once: a handler error redelivers the message
// with backoff, and after MaxDeliveryAttempts it goes to the dead-letter topic.
// Handlers must therefore tolerate duplicates. An error marked Permanent skips
// the retries.
package bus

import (
	"context"
	"errors"
	"time"
)

// Topic names of the platform. Clients that build on the platform define
// their own topics; the platform neither publishes to nor reads from them.
const (
	// TopicProcessing carries documents to extract (models.DocumentJob)
	// Producer: api
	// Consumer: processor
	TopicProcessing = "processing"

	// TopicEvents carries what the platform reports about its work (pkg/events)
	// Producers: processor, dispatcher (events of fact writes)
	// Consumers: dispatcher (webhooks) and any client (each with its own consumer name)
	TopicEvents = "events"

	// TopicDeadLetter receives messages that failed MaxDeliveryAttempts times or permanently
	TopicDeadLetter = "dead-letter-queue"
)

// Consumer names. With Kafka they are the consumer group; with a
// subscription-based transport they name the subscription.
const (
	ConsumerProcessor = "processor"
	// ConsumerDispatcher turns events into webhook deliveries
	ConsumerDispatcher = "dispatcher"
	// ConsumerOps holds dead-lettered messages for inspection and replay
	ConsumerOps = "ops"
)

// Route is one topic and the platform service that consumes it. Clients may
// consume TopicEvents too, under their own consumer names.
type Route struct {
	Topic    string
	Consumer string
	// DeadLetter routes failed messages to TopicDeadLetter
	DeadLetter bool
}

// Topology lists the platform's topics and subscriptions. cmd/bus setup
// creates exactly these; services only check that they exist.
func Topology() []Route {
	return []Route{
		{Topic: TopicProcessing, Consumer: ConsumerProcessor, DeadLetter: true},
		{Topic: TopicEvents, Consumer: ConsumerDispatcher, DeadLetter: true},
		{Topic: TopicDeadLetter, Consumer: ConsumerOps},
	}
}

// AllTopics returns every topic name
func AllTopics() []string {
	return TopicsOf(Topology())
}

// TopicsOf returns the topic names of routes, without duplicates
func TopicsOf(routes []Route) []string {
	seen := map[string]bool{}
	topics := make([]string, 0, len(routes))
	for _, r := range routes {
		if !seen[r.Topic] {
			seen[r.Topic] = true
			topics = append(topics, r.Topic)
		}
	}
	return topics
}

// Message is one message on the bus
type Message struct {
	// ID is the transport's message ID (Kafka: topic/partition/offset)
	ID string
	// Key orders messages: messages with the same key are delivered in order
	// (Kafka partition key). Never put identifiers in it.
	Key []byte
	// Value is the payload
	Value []byte
	// Attributes are string metadata (Kafka headers)
	Attributes map[string]string
	// DeliveryAttempt counts deliveries, starting at 1; 0 when the transport does not report it
	DeliveryAttempt int
}

// Handler processes one message. An error redelivers it, unless it is Permanent.
type Handler func(ctx context.Context, msg Message) error

// permanentError marks a failure that a retry cannot fix
type permanentError struct{ err error }

func (e *permanentError) Error() string { return e.err.Error() }
func (e *permanentError) Unwrap() error { return e.err }

// Permanent marks err as one that redelivery cannot fix, such as a message that
// cannot be decoded: the message goes to the dead-letter topic at once.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return &permanentError{err: err}
}

// IsPermanent reports whether err, or an error it wraps, was marked Permanent
func IsPermanent(err error) bool {
	var p *permanentError
	return errors.As(err, &p)
}

// Publisher publishes messages to topics
type Publisher interface {
	// Publish sends one message and waits for the bus to accept it
	Publish(ctx context.Context, topic string, key, value []byte) error
	// PublishBatch sends several messages to one topic
	PublishBatch(ctx context.Context, topic string, messages []Message) error
	Close() error
}

// Subscriber consumes one topic as one consumer
type Subscriber interface {
	// Start processes messages with handler until ctx is cancelled
	Start(ctx context.Context, handler Handler) error
	Close() error
}

// Drainer is a Subscriber that can also handle what is ready now and
// return, for workers started per request (NOEMR_WORKER_MODE=drain). The
// PostgreSQL bus implements it.
type Drainer interface {
	// Drain handles ready messages until none is ready or ctx ends; messages
	// in hand when ctx ends are finished. It returns how many it handled.
	Drain(ctx context.Context, handler Handler) (int, error)
}

// RetryPolicy bounds redelivery. The Kafka consumer applies it.
type RetryPolicy struct {
	MaxDeliveryAttempts int
	MinBackoff          time.Duration
	MaxBackoff          time.Duration
	// DeadLetterTopic defaults to TopicDeadLetter
	DeadLetterTopic string
}

// Backoff is the wait before delivery attempt n+1 after attempt n failed
func (p RetryPolicy) Backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := p.MinBackoff
	for i := 1; i < attempt && d < p.MaxBackoff; i++ {
		d *= 2
	}
	if d > p.MaxBackoff {
		d = p.MaxBackoff
	}
	return d
}

// Dead-letter attributes added by the Kafka consumer. They never carry error text,
// which may contain patient data.
const (
	AttrSourceTopic = "noemr-dead-letter-source-topic"
	AttrConsumer    = "noemr-dead-letter-consumer"
	AttrAttempts    = "noemr-dead-letter-attempts"
)
