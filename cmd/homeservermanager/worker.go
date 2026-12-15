package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/DaraSamii/HomeServerManager/internal/files"
	"github.com/DaraSamii/HomeServerManager/internal/metrics"
	"github.com/DaraSamii/HomeServerManager/internal/server"
	"github.com/DaraSamii/HomeServerManager/internal/term"
)

// workers starts one `homeservermanager worker` process per signed-in user, running as that user, and proxies the
// user's API calls to it over a Unix socket in dir (mode 0700, so only the front can connect).
// shortcut: a worker lives until it crashes or the service stops, not until its user signs out; that keeps
// terminals alive like tmux. Add an idle timeout if many users sign in.
type workers struct {
	dir      string
	accts    map[string]account
	setCreds bool // false in dev mode: the worker runs as the same user as the front
	mu       sync.Mutex
	run      map[string]*worker
	failed   map[string]time.Time // when a user's worker last exited within a few seconds of its start
	closed   bool                 // set by stopAll: no new workers
}

// retryAfter is how long a user's crashing worker is not restarted, so open tabs do not fork one every request.
const retryAfter = 10 * time.Second

type worker struct {
	http.Handler
	stdin io.WriteCloser // the worker exits when this closes; keep it referenced
	done  chan struct{}  // closed when the worker has exited
}

func (ws *workers) get(name string) (http.Handler, error) {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	if ws.closed {
		return nil, errors.New("the server is stopping")
	}
	if w := ws.run[name]; w != nil {
		return w, nil
	}
	if t, ok := ws.failed[name]; ok && time.Since(t) < retryAfter {
		return nil, errors.New("your session on the server failed to start; see the server log")
	}
	a, ok := ws.accts[name]
	if !ok {
		return nil, errors.New("not an allowed user") // cannot happen: sessions are made only for allowed users
	}
	w, err := ws.start(a)
	if err != nil {
		return nil, err
	}
	ws.run[name] = w
	return w, nil
}

func (ws *workers) start(a account) (*worker, error) {
	sock := filepath.Join(ws.dir, a.name+".sock")
	os.Remove(sock) // left over from a crash
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	ul := ln.(*net.UnixListener)
	ul.SetUnlinkOnClose(false) // the worker keeps listening on its copy after this one closes
	lf, err := ul.File()
	ul.Close()
	if err != nil {
		return nil, err
	}
	defer lf.Close()

	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(exe, "worker")
	cmd.Dir = a.home
	lang := os.Getenv("LANG")
	if lang == "" {
		lang = "C.UTF-8"
	}
	cmd.Env = []string{"HOME=" + a.home, "USER=" + a.name, "LOGNAME=" + a.name, "SHELL=" + a.shell, "LANG=" + lang,
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"}
	cmd.ExtraFiles = []*os.File{lf} // fd 3 in the worker
	if ws.setCreds {
		cred := &syscall.Credential{Uid: uint32(a.uid), Gid: uint32(a.gid)}
		if u, err := user.Lookup(a.name); err == nil {
			if ids, err := u.GroupIds(); err == nil {
				for _, id := range ids {
					if g, err := strconv.Atoi(id); err == nil {
						cred.Groups = append(cred.Groups, uint32(g))
					}
				}
			}
		}
		if cred.Groups == nil {
			cred.Groups = []uint32{uint32(a.gid)} // never keep root's supplementary groups
		}
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: cred}
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, outW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout, cmd.Stderr = outW, outW
	err = cmd.Start()
	outW.Close()
	if err != nil {
		out.Close()
		return nil, err
	}
	log.Printf("worker for %s started (pid %d, uid %d)", a.name, cmd.Process.Pid, a.uid)
	started := time.Now()

	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		},
		IdleConnTimeout: time.Minute,
	}
	w := &worker{stdin: stdin, done: make(chan struct{}), Handler: &httputil.ReverseProxy{
		Rewrite:       func(pr *httputil.ProxyRequest) { pr.SetURL(&url.URL{Scheme: "http", Host: "worker"}) },
		Transport:     tr,
		FlushInterval: -1, // the terminal output stream must reach the browser at once
		ErrorHandler: func(rw http.ResponseWriter, r *http.Request, err error) {
			log.Printf("worker for %s: %v", a.name, err)
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusBadGateway)
			rw.Write([]byte(`{"error":"your session on the server stopped; try again"}` + "\n"))
		},
	}}
	go func() {
		sc := bufio.NewScanner(out)
		for sc.Scan() {
			log.Printf("[%s] %s", a.name, sc.Text())
		}
		io.Copy(io.Discard, out) // after a line over 64 KiB: keep draining so the worker does not die of SIGPIPE
		out.Close()
		err := cmd.Wait() // after the output is read, as exec.Cmd asks
		log.Printf("worker for %s exited: %v", a.name, err)
		close(w.done)
		stdin.Close()
		tr.CloseIdleConnections()
		ws.mu.Lock()
		if ws.run[a.name] == w {
			delete(ws.run, a.name) // the next request starts a new one
		}
		if time.Since(started) < 3*time.Second {
			ws.failed[a.name] = time.Now()
		}
		ws.mu.Unlock()
	}()
	return w, nil
}

// stopAll asks every worker to exit (each closes its terminals first) and waits up to 3 s for them.
func (ws *workers) stopAll() {
	ws.mu.Lock()
	ws.closed = true
	var all []*worker
	for _, w := range ws.run {
		w.stdin.Close()
		all = append(all, w)
	}
	ws.mu.Unlock() // the exit goroutines take the lock to remove themselves
	limit := time.After(3 * time.Second)
	for _, w := range all {
		select {
		case <-w.done:
		case <-limit:
			return
		}
	}
}

// runWorker serves the API as the current user on the listener passed as fd 3, until stdin closes.
func runWorker() error {
	f := os.NewFile(3, "listener")
	ln, err := net.FileListener(f) // dups the fd with close-on-exec
	f.Close()                      // so terminal shells do not inherit the socket
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(context.Background())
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
	cfg, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	terms := term.NewManager(os.Getenv("SHELL"))
	go func() {
		io.Copy(io.Discard, os.Stdin) // EOF: the front stopped or asked us to
		terms.CloseAll()
		os.Exit(0)
	}()
	log.SetFlags(0) // the front adds the time
	log.Printf("serving %s as uid %d", home, os.Getuid())
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: server.API(server.Deps{Procs: procs, Sys: metrics.NewSysReader("/proc"),
		UID: os.Getuid(), Dash: dash, Files: fm, Term: terms, ConfigDir: filepath.Join(cfg, "homeservermanager")})}
	return srv.Serve(ln)
}
