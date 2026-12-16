// Command recipe-mcp serves the recipe tools over MCP.
//
// With no flags it speaks MCP over stdin and stdout, which is what Claude
// Desktop, Claude Code and other local MCP clients expect. With -http it
// serves MCP's streamable HTTP transport at /mcp, plus /healthz, so it can run
// as a remote server (for example in a container).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/sayadyanh/recipe-agent-go/internal/catalog"
	"github.com/sayadyanh/recipe-agent-go/internal/recipetools"
)

func main() {
	addr := flag.String("http", "", "serve streamable HTTP on this address (e.g. :8080) instead of stdio")
	flag.Parse()

	// stdout carries the MCP protocol in stdio mode, so logs go to stderr.
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	server := recipetools.NewServer(catalog.Default(), recipetools.Version)
	var err error
	if *addr == "" {
		err = server.Run(ctx, &mcp.StdioTransport{})
	} else {
		err = serveHTTP(ctx, log, server, *addr)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func serveHTTP(ctx context.Context, log *slog.Logger, server *mcp.Server, addr string) error {
	mux := http.NewServeMux()
	// Stateless: the tools keep no per-client state, so any instance can
	// answer any request and the server scales horizontally.
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(
		func(*http.Request) *mcp.Server { return server },
		&mcp.StreamableHTTPOptions{Stateless: true, Logger: log},
	))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})

	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("serving MCP over streamable HTTP", "addr", addr, "path", "/mcp")

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}
