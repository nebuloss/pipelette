// Command pipelette is a multi-protocol terminal test server. Everything
// behind the protocols is emulated: no shell, no host account, no disk.
package main

import (
	"bufio"
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nebuloss/pipelette/internal/admin"
	"github.com/nebuloss/pipelette/internal/config"
	"github.com/nebuloss/pipelette/internal/control"
	"github.com/nebuloss/pipelette/internal/logring"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/store"
	"github.com/nebuloss/pipelette/internal/version"
)

// usage is the help text, a resource embedded at build time.
//
//go:embed res/usage.txt
var usage string

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "run":
		err = run(args)
	case "check-config":
		err = checkConfig(args)
	case "list":
		list(os.Stdout)
	case "token":
		err = token(args, os.Stdout)
	case "sessions":
		err = sessions(args, os.Stdout)
	case "hash-password":
		err = hashPassword(os.Stdin, os.Stdout)
	case "version", "-version", "--version":
		fmt.Println("pipelette", version.Version)
	case "help", "-h", "-help", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "pipelette: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "pipelette:", err)
		os.Exit(1)
	}
}

type common struct {
	config string
	state  string
}

func flags(name string, args []string) (common, error) {
	c, fs := flagSet(name)
	err := fs.Parse(args)
	if err == nil && fs.NArg() > 0 {
		err = fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return *c, err
}

func flagSet(name string) (*common, *flag.FlagSet) {
	c := &common{}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.StringVar(&c.config, "config", "/etc/pipelette/pipelette.yaml", "configuration file")
	fs.StringVar(&c.state, "state", "", "state directory (database, host keys); overrides state_dir")
	return c, fs
}

func load(c common) (*config.Config, error) {
	cfg, err := config.Load(c.config)
	if err != nil {
		return nil, err
	}
	if c.state != "" {
		cfg.StateDir = c.state
	}
	return cfg, nil
}

// dbFile is the state database inside the state directory.
func dbFile(stateDir string) string { return filepath.Join(stateDir, "pipelette.db") }

func run(args []string) error {
	c, err := flags("run", args)
	if err != nil {
		return err
	}
	cfg, err := load(c)
	if err != nil {
		return err
	}
	log, closeLog, err := newLogger(cfg.Log)
	if err != nil {
		return err
	}
	defer closeLog()
	// The latest records, debug included, for the admin UI's Logs pages.
	logs := logring.New(logRecords)
	log = slog.New(logring.Tee(log.Handler(), logs))
	if err := os.MkdirAll(cfg.StateDir, 0o700); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, created, err := store.Open(ctx, dbFile(cfg.StateDir))
	if err != nil {
		return err
	}
	defer st.Close()
	// The log goes on from the last run's: its records back in the ring,
	// and every new one stored (after the servers stop, before the
	// database closes: defers run last first).
	if old, err := st.Logs(ctx, store.KeepLogs); err != nil {
		log.Warn("Could not read the stored log", "err", err)
	} else {
		write, stopLogs := st.LogWriter()
		defer stopLogs()
		for _, r := range logs.Restore(old) {
			write(r)
		}
		logs.SetSink(write)
	}
	srv := server.New(log, server.Options{StateDir: cfg.StateDir, QuotaBytes: cfg.Files.QuotaBytes})
	defer srv.Shutdown()
	ctl := control.New(st, srv, log)
	if created {
		if err := ctl.Seed(ctx); err != nil {
			return err
		}
	}
	log.Info("pipelette is starting", "version", version.Version, "state", cfg.StateDir)
	if err := ctl.Load(ctx); err != nil {
		return err
	}

	errc := make(chan error, 1)
	if cfg.Admin.Listen != "" {
		h := admin.New(ctl, log.With("component", "admin"), admin.Options{
			PasswordHash: cfg.Admin.Password,
			SessionIdle:  time.Duration(cfg.Admin.SessionHours) * time.Hour,
			Secure:       cfg.Admin.SecureCookie,
			Logs:         logs,
			StateDir:     cfg.StateDir,
		})
		hs := &http.Server{Addr: cfg.Admin.Listen, Handler: h, ReadHeaderTimeout: 10 * time.Second,
			ErrorLog: slog.NewLogLogger(log.Handler(), slog.LevelWarn)}
		nl, err := net.Listen("tcp", cfg.Admin.Listen)
		if err != nil {
			return fmt.Errorf("admin.listen: %w", err)
		}
		log.Info("Admin UI is listening", "url", "http://"+nl.Addr().String()+"/")
		go func() { errc <- hs.Serve(nl) }()
		defer func() {
			sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			hs.Shutdown(sctx)
		}()
	} else {
		log.Warn("no admin UI: admin.listen is not set; servers and accounts can only be read from the database")
	}
	select {
	case <-ctx.Done():
	case err := <-errc:
		return fmt.Errorf("admin UI: %w", err)
	}
	log.Info("pipelette is stopping")
	return nil
}

func checkConfig(args []string) error {
	c, err := flags("check-config", args)
	if err != nil {
		return err
	}
	cfg, err := load(c)
	if err != nil {
		return err
	}
	fmt.Printf("%s: ok\n", c.config)
	db := dbFile(cfg.StateDir)
	if _, err := os.Stat(db); errors.Is(err, os.ErrNotExist) {
		fmt.Printf("%s: none yet (run creates it with the default servers)\n", db)
		return nil
	}
	ctx := context.Background()
	st, _, err := store.Open(ctx, db)
	if err != nil {
		return err
	}
	defer st.Close()
	srv := server.New(slog.New(slog.DiscardHandler), server.Options{StateDir: cfg.StateDir})
	accounts, err := st.Accounts(ctx)
	if err != nil {
		return err
	}
	var errs []error
	listeners, err := st.Listeners(ctx)
	if err != nil {
		return err
	}
	for _, l := range listeners {
		if err := srv.Check(l); err != nil {
			errs = append(errs, fmt.Errorf("server %s: %w", l.Name, err))
		}
		for _, a := range accounts {
			if a.Listener != l.ID {
				continue
			}
			if err := srv.CheckAccount(l.Proto, a); err != nil {
				errs = append(errs, fmt.Errorf("server %s, account %s: %w", l.Name, a.Name, err))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	fmt.Printf("%s: ok (%d servers, %d accounts)\n", db, len(listeners), len(accounts))
	return nil
}

// logRecords is how many log records the admin UI's Logs pages can show.
const logRecords = store.KeepLogs

func newLogger(c config.Log) (*slog.Logger, func(), error) {
	var w io.Writer = os.Stderr
	closer := func() {}
	if c.File != "" {
		f, err := os.OpenFile(c.File, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o640)
		if err != nil {
			return nil, nil, err
		}
		w, closer = f, func() { f.Close() }
	}
	var level slog.Level
	if c.Level != "" {
		if err := level.UnmarshalText([]byte(c.Level)); err != nil {
			return nil, nil, err
		}
	}
	opts := &slog.HandlerOptions{Level: level}
	if c.Format == "json" {
		return slog.New(slog.NewJSONHandler(w, opts)), closer, nil
	}
	return slog.New(slog.NewTextHandler(w, opts)), closer, nil
}

func list(w io.Writer) {
	for _, l := range plugin.AllListers() {
		fmt.Fprintf(w, "%s:\n", l.Kind())
		for _, info := range l.Infos() {
			fmt.Fprintf(w, "  %-20s %-12s %s\n", info.Name, info.Maturity, info.Summary)
			if len(info.Specs) > 0 {
				specs := make([]string, len(info.Specs))
				for i, s := range info.Specs {
					specs[i] = s.String()
				}
				fmt.Fprintf(w, "  %-20s %-12s implements %s\n", "", "", strings.Join(specs, ", "))
			} else {
				fmt.Fprintf(w, "  %-20s %-12s reference: %s\n", "", "", info.Reference)
			}
		}
		fmt.Fprintln(w)
	}
}

func hashPassword(r io.Reader, w io.Writer) error {
	if f, ok := r.(*os.File); ok {
		if fi, err := f.Stat(); err == nil && fi.Mode()&os.ModeCharDevice != 0 {
			// Shown as typed: pipe it in (read -rs) to hide it.
			fmt.Fprint(os.Stderr, "Password: ")
		}
	}
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	pw := strings.TrimRight(line, "\r\n")
	if pw == "" {
		return errors.New("empty password")
	}
	h, err := secret.Hash(pw)
	if err != nil {
		return err
	}
	fmt.Fprintln(w, h)
	return nil
}
