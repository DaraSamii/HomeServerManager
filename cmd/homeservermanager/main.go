// Command homeservermanager is the HomeServerManager server.
//
// `serve` runs the front: it serves the web page and the sign-in, checks Linux user names and passwords with PAM,
// and passes each signed-in user's API calls to a `worker` process that runs as that user. Run as root it serves
// every user named in -users; run as a normal user it serves only that user (for development).
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/auth"
	"github.com/DaraSamii/HomeServerManager/internal/metrics"
	"github.com/DaraSamii/HomeServerManager/internal/pam"
	"github.com/DaraSamii/HomeServerManager/internal/server"
	"github.com/DaraSamii/HomeServerManager/web"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: homeservermanager version | serve [flags] (see serve -h)")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "version":
		fmt.Println(version)
	case "serve":
		err = serveCmd(os.Args[2:])
	case "worker": // started by serve, never by hand
		err = runWorker()
	default:
		fmt.Fprintln(os.Stderr, "unknown command", os.Args[1])
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func serveCmd(args []string) error {
	me, err := user.Current()
	if err != nil {
		return err
	}
	stateDef := os.Getenv("STATE_DIRECTORY") // set by systemd's StateDirectory=
	if stateDef == "" {
		cfg, _ := os.UserConfigDir()
		stateDef = filepath.Join(cfg, "homeservermanager")
	}
	logDef := ""
	if d := os.Getenv("LOGS_DIRECTORY"); d != "" { // set by systemd's LogsDirectory=
		logDef = filepath.Join(d, "homeservermanager.log")
	}
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:8787", "listen address; any address but loopback is served over HTTPS")
	users := fs.String("users", me.Username, "comma-separated Linux users who may sign in")
	service := fs.String("pam-service", "homeservermanager", "PAM service (a file in /etc/pam.d) that checks passwords")
	state := fs.String("state", stateDef, "folder for the TLS certificate and key")
	logFile := fs.String("log", logDef, "also append the log to this file")
	proxy := fs.Bool("proxy", false, "a reverse proxy on this machine forwards to -addr: take the client address from its X-Forwarded-For")
	extra := fs.String("hosts", "", "comma-separated extra host names to answer to, such as the proxy's public name")
	probe := fs.String("probe", "1.1.1.1:443,9.9.9.9:443", "outside addresses to connect to once a minute to see if the internet works; empty turns it off")
	links := fs.String("links", os.Getenv("LINKS"), "buttons on the dashboard and the sign-in page that open other pages: Name=URL, separated by commas; the default is $LINKS")
	fs.Parse(args)

	if *logFile != "" {
		f, err := os.OpenFile(*logFile, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o640)
		if err != nil {
			return err
		}
		defer f.Close()
		log.SetOutput(io.MultiWriter(os.Stderr, f))
	}
	names := strings.Split(*users, ",")
	root := os.Geteuid() == 0
	if !root && (len(names) != 1 || names[0] != me.Username) {
		return fmt.Errorf("only root can serve other users; run as root or use -users %s", me.Username)
	}
	accts, err := loadAccounts(names)
	if err != nil {
		return err
	}
	list := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
	}
	public := list(*extra)
	var certs []metrics.CertTarget
	if *proxy { // the proxy on this machine holds the certificate
		for _, h := range public {
			certs = append(certs, metrics.CertTarget{Name: h, Addr: "127.0.0.1:443"})
		}
	} else if h, port, err := net.SplitHostPort(*addr); err == nil && !isLoopback(h) {
		if ip := net.ParseIP(h); h == "" || ip != nil && ip.IsUnspecified() {
			h = "127.0.0.1"
		}
		certs = append(certs, metrics.CertTarget{Name: "This dashboard", Addr: net.JoinHostPort(h, port)})
	}
	watch := metrics.NewWatcher(*state, certs, list(*probe))
	return serve(*addr, *service, *state, root, *proxy, append(hostNames(), public...), accts, watch, parseLinks(*links))
}

func isLoopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

func serve(addr, service, state string, root, proxy bool, hosts []string, accts map[string]account, watch *metrics.Watcher, links []server.Link) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	loopback := isLoopback(host)

	sockDir := os.Getenv("RUNTIME_DIRECTORY") // systemd's RuntimeDirectory=, mode 0700
	if sockDir == "" {
		if sockDir, err = os.MkdirTemp("", "homeservermanager-"); err != nil {
			return err
		}
		defer os.RemoveAll(sockDir)
	}
	ws := &workers{dir: sockDir, accts: accts, setCreds: root, run: map[string]*worker{}, failed: map[string]time.Time{}}
	allowed := make([]string, 0, len(accts))
	for n := range accts {
		allowed = append(allowed, n)
	}
	slices.Sort(allowed)
	check := func(name, password, ip string) error {
		if _, ok := accts[name]; !ok {
			time.Sleep(2 * time.Second)               // about as long as PAM's fail delay, so the reply time does not tell who is allowed
			return errors.New("a name not in -users") // the name itself is not logged: it may be a mistyped password
		}
		if err := pam.Check(service, name, password, ip); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM) // systemd stops with SIGTERM
	defer stop()
	h := server.New(server.Front{UI: web.Static(), Sessions: auth.NewSessions(7 * 24 * time.Hour),
		Cookie: "hsm_" + port, Hosts: hosts, Check: check, Backend: ws.get, Network: watch.Read, Links: links})
	if proxy {
		h = auth.FromProxy(h)
	}
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: 5 * time.Second, Handler: h}
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		watch.Run(ctx)
	}()
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		ws.stopAll() // workers close their terminals, which ends the streams Shutdown would otherwise wait on
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(c); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()
	log.Printf("homeservermanager %s: users %s may sign in (PAM service %q)", version, strings.Join(allowed, ","), service)
	if loopback { // plain HTTP: the traffic never leaves this machine
		log.Printf("serving http://%s", addr)
		err = srv.ListenAndServe()
	} else {
		cert, fp, cerr := selfSigned(state) // a new name: `:=` on err would shadow the one returned below
		if cerr != nil {
			return cerr
		}
		srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
		log.Printf("serving https://%s", addr)
		log.Printf("certificate SHA-256 fingerprint (compare it with the browser's before you accept the warning): %s", fp)
		err = srv.ListenAndServeTLS("", "")
	}
	if err != http.ErrServerClosed {
		return err
	}
	<-stopped // ListenAndServe returns as soon as Shutdown starts; wait for the open requests to finish
	<-watched // it saves its history last
	log.Print("stopped")
	return nil
}
