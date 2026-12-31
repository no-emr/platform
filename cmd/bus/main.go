// Command bus creates and checks what pkg/bus.Topology needs: the
// subscriptions of the postgres bus, or the topics of Kafka.
//
//	bus setup   # create what is missing
//	bus check   # report what is missing; exit 1 if anything is
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/no-emr/platform/pkg/bus"
	"github.com/no-emr/platform/pkg/bus/kafka"
	"github.com/no-emr/platform/pkg/bus/postgres"
	busprovider "github.com/no-emr/platform/pkg/bus/provider"
	"github.com/no-emr/platform/pkg/config"
	"github.com/no-emr/platform/pkg/db"
)

func main() {
	partitions := flag.Int("partitions", 3, "kafka: partitions per new topic")
	replication := flag.Int("replication", 1, "kafka: replication factor of new topics")
	flag.Parse()
	if flag.NArg() != 1 || (flag.Arg(0) != "setup" && flag.Arg(0) != "check") {
		fmt.Fprintln(os.Stderr, "usage: bus [-partitions 3] [-replication 1] setup|check")
		os.Exit(2)
	}
	create := flag.Arg(0) == "setup"

	if os.Getenv("SERVICE_NAME") == "" {
		os.Setenv("SERVICE_NAME", "bus")
	}
	cfg, err := config.Load()
	if err == nil {
		err = cfg.ValidateBus()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "configuration: %v\n", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	fmt.Printf("bus: %s\n", busprovider.Describe(cfg))
	if cfg.Bus.Provider == "postgres" {
		os.Exit(subscriptions(ctx, cfg, create))
	}
	states, err := kafka.EnsureTopics(ctx, cfg.Kafka, bus.AllTopics(), create, *partitions, *replication)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bus %s: %v\n", flag.Arg(0), err)
		os.Exit(1)
	}
	missing := 0
	for _, s := range states {
		fmt.Printf("  %-8s %s\n", s.State, s.Topic)
		if s.State == "missing" {
			missing++
		}
	}
	if missing > 0 {
		os.Exit(1)
	}
}

// subscriptions creates or checks the postgres bus's subscriptions
func subscriptions(ctx context.Context, cfg *config.Config, create bool) int {
	conn, err := db.NewPostgres(cfg.Database)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bus database: %v\n", err)
		return 1
	}
	defer conn.Close()
	routes := bus.Topology()
	if create {
		for _, r := range routes {
			if err := postgres.Subscribe(ctx, conn, r.Topic, r.Consumer); err != nil {
				fmt.Fprintf(os.Stderr, "bus setup: %v\n", err)
				return 1
			}
		}
	}
	have, err := postgres.Subscriptions(ctx, conn, routes)
	if err != nil {
		fmt.Fprintf(os.Stderr, "bus check: %v\n", err)
		return 1
	}
	missing := 0
	for _, r := range routes {
		state := "present"
		if !have[r] {
			state, missing = "missing", missing+1
		}
		fmt.Printf("  %-8s %s <- %s\n", state, r.Topic, r.Consumer)
	}
	if missing > 0 {
		return 1
	}
	return 0
}
