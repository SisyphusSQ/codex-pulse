// Command codex-page-audit previews a single main session without opening a
// Pulse database, launching Codex or connecting to a reporting server.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"github.com/SisyphusSQ/codex-pulse/internal/lightindex"
)

func main() {
	home := flag.String("home", "", "confirmed Codex Home")
	rollout := flag.String("rollout", "", "current rollout absolute path")
	session := flag.String("session", "", "main session ID")
	from := flag.String("from", "", "inclusive RFC3339 timestamp")
	until := flag.String("until", "", "exclusive RFC3339 timestamp")
	flag.Parse()
	start, e := time.Parse(time.RFC3339, *from)
	end, f := time.Parse(time.RFC3339, *until)
	if e != nil || f != nil || !end.After(start) || *home == "" || *rollout == "" || *session == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	result, err := lightindex.PreviewRolloutPages(ctx, *home, *rollout, *session, start, end)
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(result)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
