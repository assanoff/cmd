// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/assanoff/cmd/fm/internal/library"
	"github.com/assanoff/cmd/fm/internal/search"
	"github.com/assanoff/cmd/fm/internal/web"
)

func serveCommand() *command {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	var (
		addr   = fs.String("a", "", "address to listen on (default: every interface)")
		port   = fs.String("p", "", "port (default "+library.DefaultPort+")")
		prefix = fs.String("prefix", "", `path the feeds hang under (default "/radio")`)
		base   = fs.String("u", "", "canonical base URL the episode GUIDs are built on\n"+
			"(default: this machine's address on the local network)")
		quiet = fs.Bool("q", false, "do not log requests")
	)
	return &command{
		name:  "serve",
		usage: "serve [-a addr] [-p port] [-prefix path] [-u url] [-q] [dir]",
		short: "Serve a library: feeds for podcast clients, pages to listen in a browser",
		flags: fs,
		run: func(ctx context.Context, args []string) error {
			if len(args) > 1 {
				return usagef("serve takes one directory at most")
			}
			root := "."
			if len(args) == 1 {
				root = args[0]
			}
			cfg := library.LoadConfig().
				With("PORT", *port).With("PREFIX", *prefix).With("BASE_URL", *base)
			if p := cfg.Prefix(); p == "" || p == "/s" || p == "/static" {
				return usagef("-prefix %q would shadow the pages; pick another path", p)
			}
			lib, err := library.Open(root, cfg)
			if err != nil {
				return err
			}
			opt := web.Options{Prefix: cfg.Prefix(), BaseURL: cfg.BaseURL()}
			if !*quiet {
				opt.Log = func(format string, args ...any) {
					fmt.Fprintf(os.Stderr, "fm: "+format+"\n", args...)
				}
			}
			// Search is seek's; without it, or without its index, the pages
			// simply have no search box, and the reason is said once here.
			if finder, err := search.Open(lib.Root()); err != nil {
				fmt.Fprintf(os.Stderr, "fm: search is off: %v\n", err)
			} else {
				defer finder.Close()
				opt.Search = finder
			}
			srv, err := web.New(lib, opt)
			if err != nil {
				return err
			}
			feeds, err := srv.Feeds()
			if err != nil {
				return err
			}

			bind := listenAddr(*addr, cfg.Port())
			// Take the port before printing anything: an address on standard
			// output reads as success to whatever consumes it.
			ln, err := net.Listen("tcp", bind)
			if err != nil {
				return err
			}
			hs := &http.Server{Handler: srv, ReadHeaderTimeout: 10 * time.Second}

			fmt.Fprintf(os.Stderr, "fm: serving %s, open %s/\n", lib.Root(), cfg.BaseURL())
			for _, f := range feeds {
				fmt.Println(f)
			}

			errc := make(chan error, 1)
			go func() { errc <- hs.Serve(ln) }()
			select {
			case err := <-errc:
				if errors.Is(err, http.ErrServerClosed) {
					return nil
				}
				return err
			case <-ctx.Done():
				stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				return hs.Shutdown(stop)
			}
		},
	}
}

// listenAddr puts the -a address and the port together. An address that
// carries its own port keeps it, as it always has.
func listenAddr(addr, port string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), port)
}
