package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"bitaria/ncm-bridge/internal/auth"
	"bitaria/ncm-bridge/internal/catalog"
	"bitaria/ncm-bridge/internal/gateway"
	"bitaria/ncm-bridge/internal/rpc"
	"bitaria/ncm-bridge/internal/stream"
)

func main() {
	var debugHTTPAddr string
	var upstreamBaseURL string
	flag.StringVar(&debugHTTPAddr, "debug-http", "", "serve JSON-RPC over HTTP POST /rpc on address")
	flag.StringVar(&upstreamBaseURL, "upstream-base-url", "", "override upstream base URL for testing")
	flag.Parse()

	if strings.TrimSpace(upstreamBaseURL) == "" {
		upstreamBaseURL = strings.TrimSpace(os.Getenv("BITARIA_UPSTREAM_BASE_URL"))
	}

	jar := gateway.InitGlobalJar()
	srv := rpc.NewServer()
	gateway.RegisterCookieHandlers(srv, jar)

	var authOpts []auth.Option
	var streamOpts []stream.Option
	var catalogOpts []catalog.Option
	if upstreamBaseURL != "" {
		authOpts = append(authOpts, auth.WithBaseURL(upstreamBaseURL))
		streamOpts = append(streamOpts, stream.WithBaseURL(upstreamBaseURL))
		catalogOpts = append(catalogOpts, catalog.WithBaseURL(upstreamBaseURL))
	}

	auth.NewService(jar, authOpts...).Register(srv)
	stream.NewService(jar, streamOpts...).Register(srv)
	catalog.NewService(jar, catalogOpts...).Register(srv)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var runErr error
	if strings.TrimSpace(debugHTTPAddr) != "" {
		runErr = srv.ServeDebugHTTP(ctx, strings.TrimSpace(debugHTTPAddr))
	} else {
		runErr = srv.ServeStdio(ctx, os.Stdin, os.Stdout)
	}
	if runErr != nil {
		fmt.Fprintf(os.Stderr, "bitaria-ncm-bridge error: %v\n", runErr)
		os.Exit(1)
	}
}
