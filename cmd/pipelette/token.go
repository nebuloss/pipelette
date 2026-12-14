package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/nebuloss/pipelette/internal/store"
)

// token manages API tokens from the command line, as ozone's
// "ozone token": add NAME [-scope read|full], list, remove NAME. It
// works on the state database while pipelette runs; a token works at
// once.
func token(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("token: add NAME [-scope read|full], list, or remove NAME")
	}
	sub, args := args[0], args[1:]
	name := ""
	if (sub == "add" || sub == "remove") && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		name, args = args[0], args[1:]
	}
	c, fs := flagSet("token " + sub)
	scope := fs.String("scope", store.ScopeRead, "add: read (only reads) or full (changes everything but tokens)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if name == "" && fs.NArg() > 0 {
		name = fs.Arg(0)
	}
	cfg, err := load(*c)
	if err != nil {
		return err
	}
	db := dbFile(cfg.StateDir)
	if err := sameOwner(db); err != nil {
		return err
	}
	ctx := context.Background()
	st, _, err := store.Open(ctx, db)
	if err != nil {
		return err
	}
	defer st.Close()

	switch sub {
	case "add":
		if err := store.CheckToken(name, *scope); err != nil {
			return err
		}
		t, secret, err := st.AddToken(ctx, name, *scope)
		if errors.Is(err, store.ErrConflict) {
			return fmt.Errorf("a token is already named %s", name)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "token %s added, scope %s; its secret, shown only now:\n", t.Name, t.Scope)
		fmt.Fprintln(out, secret)
		return nil
	case "list":
		ts, err := st.Tokens(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(w, "NAME\tSCOPE\tPREFIX\tCREATED\tLAST USED")
		for _, t := range ts {
			used := "never"
			if !t.LastUsed.IsZero() {
				used = t.LastUsed.Format(time.DateTime)
			}
			fmt.Fprintf(w, "%s\t%s\t%s…\t%s\t%s\n", t.Name, t.Scope, t.Prefix, t.Created.Format(time.DateTime), used)
		}
		return w.Flush()
	case "remove":
		ts, err := st.Tokens(ctx)
		if err != nil {
			return err
		}
		for _, t := range ts {
			if t.Name == name {
				if err := st.DeleteToken(ctx, t.ID); err != nil {
					return err
				}
				fmt.Fprintf(out, "token %s revoked\n", name)
				return nil
			}
		}
		return fmt.Errorf("no token named %q", name)
	}
	return fmt.Errorf("token: unknown subcommand %q (add, list, remove)", sub)
}

// sameOwner refuses to open the database as another user than its owner:
// root would leave journal files the service cannot write.
func sameOwner(db string) error {
	fi, err := os.Stat(db)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s: no database yet (pipelette run creates it)", db)
	}
	if err != nil {
		return err
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Geteuid() {
		return fmt.Errorf("%s belongs to uid %d: run as that user, e.g. su -s /bin/sh pipelette -c 'pipelette token ...'", db, st.Uid)
	}
	return nil
}
