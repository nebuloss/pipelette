// Command pipelette is a multi-protocol terminal test server. Everything
// behind the protocols is emulated: no shell, no host account, no disk.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/nebuloss/pipelette/internal/config"
	"github.com/nebuloss/pipelette/internal/plugin"
	_ "github.com/nebuloss/pipelette/internal/plugins"
	"github.com/nebuloss/pipelette/internal/secret"
	"github.com/nebuloss/pipelette/internal/server"
	"github.com/nebuloss/pipelette/internal/version"
)

const usage = `usage: pipelette <command> [flags]

Commands:
  run            serve the configured listeners
  check-config   validate a configuration file, extensions and options included
  list           list the extensions built in, with the specifications they implement
  hash-password  read a password on standard input, print its stored form
  version        print the version
`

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
	var c common
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.StringVar(&c.config, "config", "/etc/pipelette/pipelette.json", "configuration file")
	fs.StringVar(&c.state, "state", "/var/lib/pipelette", "directory for generated host keys and certificates")
	err := fs.Parse(args)
	if err == nil && fs.NArg() > 0 {
		err = fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	return c, err
}

func run(args []string) error {
	c, err := flags("run", args)
	if err != nil {
		return err
	}
	cfg, err := config.Load(c.config)
	if err != nil {
		return err
	}
	log, closeLog, err := newLogger(cfg.Log)
	if err != nil {
		return err
	}
	defer closeLog()
	srv, err := server.New(cfg, log, server.Options{StateDir: c.state})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("pipelette starting", "version", version.Version, "listeners", len(cfg.Listeners), "users", len(cfg.Users))
	err = srv.Run(ctx, nil)
	log.Info("pipelette stopped")
	return err
}

func checkConfig(args []string) error {
	c, err := flags("check-config", args)
	if err != nil {
		return err
	}
	cfg, err := config.Load(c.config)
	if err != nil {
		return err
	}
	if _, err := server.New(cfg, slog.New(slog.DiscardHandler), server.Options{StateDir: c.state}); err != nil {
		return err
	}
	fmt.Printf("%s: ok (%d listeners, %d users)\n", c.config, len(cfg.Listeners), len(cfg.Users))
	return nil
}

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
			fmt.Fprintf(w, "  %-12s %-12s %s\n", info.Name, info.Maturity, info.Summary)
			if len(info.Specs) > 0 {
				specs := make([]string, len(info.Specs))
				for i, s := range info.Specs {
					specs[i] = s.String()
				}
				fmt.Fprintf(w, "  %-12s %-12s implements %s\n", "", "", strings.Join(specs, ", "))
			} else {
				fmt.Fprintf(w, "  %-12s %-12s reference: %s\n", "", "", info.Reference)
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
