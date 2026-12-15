// Command homeservermanager is the HomeServerManager server.
package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/files"
	"github.com/DaraSamii/HomeServerManager/internal/metrics"
	"github.com/DaraSamii/HomeServerManager/internal/server"
	"github.com/DaraSamii/HomeServerManager/internal/term"
	"github.com/DaraSamii/HomeServerManager/web"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: homeservermanager version | serve [-addr 127.0.0.1:8787]")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println(version)
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		addr := fs.String("addr", "127.0.0.1:8787", "listen address (loopback only until login exists)")
		fs.Parse(os.Args[2:])
		if err := serve(*addr); err != nil {
			log.Fatal(err)
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown command", os.Args[1])
		os.Exit(2)
	}
}

func serve(addr string) error {
	if err := server.CheckLoopback(addr); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	procs := metrics.NewProcs("/proc", os.Getuid())
	go procs.Run(ctx, 2*time.Second)
	dash := metrics.NewCollector("/proc", "/sys", "/etc")
	go dash.Run(ctx, 2*time.Second)

	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	fm, err := files.Open(home)
	if err != nil {
		return err
	}
	terms := term.NewManager(os.Getenv("SHELL"))
	token := rand.Text()
	cfg, err := os.UserConfigDir()
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: 5 * time.Second,
		Handler: server.New(server.Deps{Procs: procs, Sys: metrics.NewSysReader("/proc"), UID: os.Getuid(), UI: web.Static(),
			Token: token, Dash: dash, Files: fm, Term: terms, ConfigDir: filepath.Join(cfg, "homeservermanager")}),
	}
	go func() {
		<-ctx.Done()
		terms.CloseAll() // ends the terminal streams, which Shutdown would otherwise wait on
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	// The token is the only lock until login exists (M1): anyone who can read this output can use the server.
	log.Printf("serving %s as uid %d; open http://%s/?token=%s", home, os.Getuid(), addr, token)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}
