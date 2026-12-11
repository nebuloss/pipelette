// Package server starts the configured listeners and runs connections
// through their transport, protocol and backend extensions.
package server

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/config"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
	"github.com/nebuloss/pipelette/internal/vfs"
)

// Options are the server's own settings (command line, not config file).
type Options struct {
	// StateDir keeps generated host keys and certificates.
	StateDir string
}

// Server is a configured, not yet running, set of listeners.
type Server struct {
	cfg       *config.Config
	opt       Options
	log       *slog.Logger
	users     *auth.Users
	seed      *vfs.FS
	listeners []*listener
}

type listener struct {
	cfg       config.Listener
	transport plugin.Transport
	handler   plugin.Handler
	log       *slog.Logger
	slots     chan struct{}
}

// New resolves every extension named in the configuration and builds the
// handlers, so a bad name or option fails here, before anything listens.
func New(cfg *config.Config, log *slog.Logger, opt Options) (*Server, error) {
	users, err := auth.New(cfg.Users)
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, opt: opt, log: log, users: users, seed: vfs.Seed()}
	var errs []error
	for _, u := range cfg.Users {
		if u.Backend == "" {
			continue
		}
		if _, err := s.backend(u.Backend, u.BackendOptions); err != nil {
			errs = append(errs, fmt.Errorf("user %s: %w", u.Name, err))
		}
	}
	for _, lc := range cfg.Listeners {
		l, err := s.prepare(lc)
		if err != nil {
			errs = append(errs, fmt.Errorf("listener %s: %w", lc.Name, err))
			continue
		}
		s.listeners = append(s.listeners, l)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) backend(name string, opts []byte) (plugin.Backend, error) {
	factory, _, err := plugin.Backends.Lookup(name)
	if err != nil {
		return nil, err
	}
	b, err := factory(opts)
	if err != nil {
		return nil, fmt.Errorf("backend %s: %w", name, err)
	}
	return b, nil
}

func (s *Server) prepare(lc config.Listener) (*listener, error) {
	tr, _, err := plugin.Transports.Lookup(lc.Transport)
	if err != nil {
		return nil, err
	}
	proto, _, err := plugin.Protocols.Lookup(lc.Proto)
	if err != nil {
		return nil, err
	}
	if lc.Backend != "" {
		if _, err := s.backend(lc.Backend, lc.BackendOptions); err != nil {
			return nil, err
		}
	}
	log := s.log.With("listener", lc.Name)
	env := plugin.Env{
		Log:        log,
		Listener:   lc,
		Users:      s.users,
		StateDir:   s.opt.StateDir,
		NewFiles:   func() *vfs.FS { return s.seed.Clone(s.cfg.Files.QuotaBytes) },
		RunBackend: s.runBackend(lc),
	}
	h, err := proto(lc.Options, env)
	if err != nil {
		return nil, fmt.Errorf("protocol %s: %w", lc.Proto, err)
	}
	return &listener{cfg: lc, transport: tr, handler: h, log: log, slots: make(chan struct{}, lc.MaxConns)}, nil
}

// runBackend picks the listener's backend, else the user's, else the
// default.
func (s *Server) runBackend(lc config.Listener) func(context.Context, *session.Session, auth.User) error {
	return func(ctx context.Context, sess *session.Session, u auth.User) error {
		name, opts := config.DefaultBackend, []byte(nil)
		switch {
		case lc.Backend != "":
			name, opts = lc.Backend, lc.BackendOptions
		case u.Backend != "":
			name, opts = u.Backend, u.BackendOptions
		}
		b, err := s.backend(name, opts)
		if err != nil {
			return err
		}
		sess.SetFact("backend", name)
		return b.Run(ctx, sess)
	}
}

// Addrs returns the bound addresses once Run has started listening.
type Addrs map[string]net.Addr

// Run listens on every address and serves until ctx is cancelled. ready,
// if not nil, receives the bound addresses once all listeners are open.
func (s *Server) Run(ctx context.Context, ready chan<- Addrs) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var opened []net.Listener
	addrs := Addrs{}
	for _, l := range s.listeners {
		nl, err := l.transport(ctx, l.cfg.Addr, l.cfg.TransportOptions, plugin.TransportEnv{Log: l.log, StateDir: s.opt.StateDir})
		if err != nil {
			for _, o := range opened {
				o.Close()
			}
			return fmt.Errorf("listener %s: %w", l.cfg.Name, err)
		}
		opened = append(opened, nl)
		addrs[l.cfg.Name] = nl.Addr()
		l.log.Info("listening", "addr", nl.Addr().String(), "proto", l.cfg.Proto, "transport", l.cfg.Transport)
	}
	if ready != nil {
		ready <- addrs
	}

	var wg sync.WaitGroup
	for i, l := range s.listeners {
		nl := opened[i]
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.accept(ctx, l, nl, &wg)
		}()
	}
	<-ctx.Done()
	for _, nl := range opened {
		nl.Close()
	}
	// Every connection is closed by its AfterFunc, which ends its session.
	wg.Wait()
	return nil
}

func (s *Server) accept(ctx context.Context, l *listener, nl net.Listener, wg *sync.WaitGroup) {
	for {
		c, err := nl.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			l.log.Error("accept", "err", err)
			return
		}
		select {
		case l.slots <- struct{}{}:
		default:
			l.log.Warn("connection refused: max_conns reached", "remote", c.RemoteAddr().String(), "max_conns", l.cfg.MaxConns)
			c.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-l.slots }()
			defer c.Close()
			// Closing the connection on shutdown unblocks the protocol.
			stop := context.AfterFunc(ctx, func() { c.Close() })
			defer stop()
			l.log.Debug("connection", "remote", c.RemoteAddr().String())
			if err := l.handler.Serve(ctx, c); err != nil && ctx.Err() == nil {
				l.log.Info("connection ended", "remote", c.RemoteAddr().String(), "err", err)
			}
		}()
	}
}
