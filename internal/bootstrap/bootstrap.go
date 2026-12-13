// Package bootstrap is the sole composition root: it wires adapters to
// use cases and dispatches subcommands. Nothing else constructs the graph.
package bootstrap

import (
	"crypto/rand"
	"encoding/hex"
	"flag"
	"fmt"
	"net/http"
	"os"

	"github.com/dh-kam/agent-room/internal/adapter/cli"
	"github.com/dh-kam/agent-room/internal/adapter/httpapi"
	"github.com/dh-kam/agent-room/internal/adapter/sqlite"
	"github.com/dh-kam/agent-room/internal/usecase"
)

var Version = "dev"

func Run(args []string) error {
	if len(args) >= 1 && (args[0] == "--version" || args[0] == "version") {
		fmt.Println("agent-room", Version)
		return nil
	}
	if len(args) < 1 {
		return fmt.Errorf("usage: agent-room <hub|sidecar|doctor|init> [flags]")
	}
	switch args[0] {
	case "hub":
		return runHub(args[1:])
	case "sidecar":
		return cli.RunSidecar(args[1:])
	case "doctor":
		return cli.RunDoctor(args[1:])
	case "init":
		return cli.RunInit(args[1:])
	default:
		return fmt.Errorf("unknown subcommand %q\nusage: agent-room <hub|sidecar|doctor|init> [flags]", args[0])
	}
}

func runHub(args []string) error {
	fs := flag.NewFlagSet("hub", flag.ContinueOnError)
	port := fs.Int("port", 8787, "listen port")
	dbPath := fs.String("db", "hub.sqlite", "sqlite db path")
	adminToken := fs.String("admin-token", os.Getenv("HUB_ADMIN_TOKEN"), "admin token")
	if err := fs.Parse(args); err != nil {
		return err
	}
	token := *adminToken
	if token == "" {
		b := make([]byte, 24)
		rand.Read(b)
		token = hex.EncodeToString(b)
	}
	store, err := sqlite.Open(*dbPath, token)
	if err != nil {
		return err
	}
	svc := usecase.NewService(store)
	fmt.Printf("hub on http://127.0.0.1:%d  admin token: %s\n", *port, token)
	return http.ListenAndServe(fmt.Sprintf("127.0.0.1:%d", *port),
		httpapi.Handler(svc, store, store))
}
