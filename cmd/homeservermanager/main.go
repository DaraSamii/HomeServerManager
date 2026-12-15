// Command homeservermanager is the HomeServerManager server.
package main

import (
	"context"
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
	"github.com/DaraSamii/HomeServerManager/internal/files"
	"github.com/DaraSamii/HomeServerManager/internal/metrics"
	"github.com/DaraSamii/HomeServerManager/internal/server"
	"github.com/DaraSamii/HomeServerManager/internal/term"
	"github.com/DaraSamii/HomeServerManager/web"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: homeservermanager version | passwd | serve [-addr 127.0.0.1:8787]")
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println(version)
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		addr := fs.String("addr", "127.0.0.1:8787", "listen address; any address but loopback is served over HTTPS")
		fs.Parse(os.Args[2:])
		if err := serve(*addr); err != nil {
			log.Fatal(err)
		}
	case "passwd":
		dir, err := configDir()
		if err == nil {
			err = passwd(filepath.Join(dir, "password"))
		}
		if err != nil {
			log.Fatal(err)
		}
	default:
		fmt.Fprintln(os.Stderr, "unknown command", os.Args[1])
		os.Exit(2)
	}
}

// configDir is where the password, certificate and wallpaper live: ~/.config/homeservermanager for the user running it.
func configDir() (string, error) {
	cfg, err := os.UserConfigDir()
	return filepath.Join(cfg, "homeservermanager"), err
}

func serve(addr string) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	pwFile := filepath.Join(dir, "password")
	if _, err := os.Stat(pwFile); err != nil {
		return fmt.Errorf("no password set for this user: run `homeservermanager passwd` first (%w)", err)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // systemd stops with SIGTERM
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

	srv := &http.Server{
		Addr:              addr,
		ReadHeaderTimeout: 5 * time.Second,
		Handler: server.New(server.Deps{Procs: procs, Sys: metrics.NewSysReader("/proc"), UID: os.Getuid(), UI: web.Static(),
			PasswordFile: pwFile, Sessions: auth.NewSessions(7 * 24 * time.Hour), Cookie: "hsm_" + port,
			Dash: dash, Files: fm, Term: terms, ConfigDir: dir, Hosts: hostNames()}),
	}
	go func() {
		<-ctx.Done()
		terms.CloseAll() // ends the terminal streams, which Shutdown would otherwise wait on
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(c)
	}()
	if loopback { // plain HTTP: the traffic never leaves this machine
		log.Printf("serving %s as uid %d on http://%s", home, os.Getuid(), addr)
		err = srv.ListenAndServe()
	} else {
		cert, fp, cerr := selfSigned(dir) // a new name: `:=` on err would shadow the one returned below
		if cerr != nil {
			return cerr
		}
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		log.Printf("serving %s as uid %d on https://%s", home, os.Getuid(), addr)
		log.Printf("certificate SHA-256 fingerprint (compare it with the browser's before you accept the warning): %s", fp)
		err = srv.ListenAndServeTLS("", "")
	}
	if err != http.ErrServerClosed {
		return err
	}
	return nil
}
