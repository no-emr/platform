// Command noemr is a thin command line over the NoEMR HTTP API (pkg/client).
//
//	NOEMR_URL    the API, default http://localhost:8086
//	NOEMR_TOKEN  a sign-in token or a system key (never a flag, so it stays
//	             out of shell history and process lists)
//
// Run noemr help for the commands. Output is plain text for people.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/no-emr/platform/pkg/client"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

// cli is one invocation: the API client, the caller's token, and where output goes
type cli struct {
	api   *client.Client
	token string
	out   io.Writer
}

// command runs with its own arguments; usage is "name args" for help
type command struct {
	usage string
	help  string
	run   func(ctx context.Context, c *cli, args []string) error
}

// errUsage asks run to print the command's usage
var errUsage = errors.New("usage")

func run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		printHelp(stdout)
		return 0
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "noemr: unknown command %q (noemr help lists them)\n", args[0])
		return 2
	}
	base := getenv("NOEMR_URL")
	if base == "" {
		base = "http://localhost:8086"
	}
	c := &cli{api: client.New(base, nil), token: getenv("NOEMR_TOKEN"), out: stdout}
	err := cmd.run(ctx, c, args[1:])
	switch {
	case err == nil:
		return 0
	case errors.Is(err, errUsage):
		fmt.Fprintf(stderr, "usage: noemr %s\n", cmd.usage)
		return 2
	}
	var apiErr *client.APIError
	if errors.As(err, &apiErr) {
		fmt.Fprintf(stderr, "noemr: %s (%d %s)\n", apiErr.Message, apiErr.Status, apiErr.Code)
	} else {
		fmt.Fprintf(stderr, "noemr: %v\n", err)
	}
	return 1
}

func printHelp(w io.Writer) {
	fmt.Fprintln(w, "noemr: the NoEMR API from the command line")
	fmt.Fprintln(w, "\nSet NOEMR_URL (default http://localhost:8086) and NOEMR_TOKEN (a sign-in token or a system key).")
	fmt.Fprintln(w, "\nCommands:")
	for _, name := range order {
		cmd := commands[name]
		fmt.Fprintf(w, "  noemr %s\n      %s\n", cmd.usage, cmd.help)
	}
}
