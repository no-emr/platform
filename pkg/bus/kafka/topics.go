package kafka

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/segmentio/kafka-go"

	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/tlsconfig"
)

// TopicState is one topic's state after EnsureTopics
type TopicState struct {
	Topic string
	// State is "exists", "created" or "missing"
	State string
}

// EnsureTopics checks that topics exist and, with create, creates the missing
// ones with the given partition count and replication factor. The platform
// (cmd/bus) and clients with their own topics use it.
func EnsureTopics(ctx context.Context, cfg config.KafkaConfig, topics []string, create bool, partitions, replication int) ([]TopicState, error) {
	if len(cfg.Brokers) == 0 {
		return nil, fmt.Errorf("no Kafka brokers configured")
	}
	tlsCfg, err := tlsconfig.Client(cfg.TLS)
	if err != nil {
		return nil, err
	}
	dialer := &kafka.Dialer{Timeout: 10 * time.Second, DualStack: true, TLS: tlsCfg}
	conn, err := dialer.DialContext(ctx, "tcp", cfg.Brokers[0])
	if err != nil {
		return nil, fmt.Errorf("connect to kafka: %w", err)
	}
	defer conn.Close()

	parts, err := conn.ReadPartitions()
	if err != nil {
		return nil, fmt.Errorf("list topics: %w", err)
	}
	existing := map[string]bool{}
	for _, p := range parts {
		existing[p.Topic] = true
	}
	var states []TopicState
	var missing []kafka.TopicConfig
	for _, t := range topics {
		if existing[t] {
			states = append(states, TopicState{Topic: t, State: "exists"})
			continue
		}
		missing = append(missing, kafka.TopicConfig{Topic: t, NumPartitions: partitions, ReplicationFactor: replication})
	}
	if len(missing) == 0 {
		return states, nil
	}
	if !create {
		for _, m := range missing {
			states = append(states, TopicState{Topic: m.Topic, State: "missing"})
		}
		return states, nil
	}

	controller, err := conn.Controller()
	if err != nil {
		return nil, fmt.Errorf("find controller: %w", err)
	}
	cconn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(controller.Host, strconv.Itoa(controller.Port)))
	if err != nil {
		return nil, fmt.Errorf("connect to controller: %w", err)
	}
	defer cconn.Close()
	if err := cconn.CreateTopics(missing...); err != nil && !errors.Is(err, kafka.TopicAlreadyExists) {
		return nil, fmt.Errorf("create topics: %w", err)
	}
	for _, m := range missing {
		states = append(states, TopicState{Topic: m.Topic, State: "created"})
	}
	return states, nil
}
