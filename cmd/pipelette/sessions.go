package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/net/websocket"

	"github.com/nebuloss/pipelette/internal/store"
)

// sessions lists, watches and closes the live sessions of a running
// pipelette, through its admin API (admin.listen):
//
//	sessions list [SERVER]   every server's, or one's
//	sessions watch ID        what the session shows its client, live, until it ends
//	sessions close ID        disconnect it
//
// With -token (or $PIPELETTE_TOKEN) it uses that API token; without, it
// makes one for the call in the state database and removes it after,
// which needs the user that owns the database.
func sessions(args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("sessions: list [SERVER], watch ID or close ID")
	}
	sub, args := args[0], args[1:]
	c, fs := flagSet("sessions " + sub)
	base := fs.String("url", "", "the admin UI's address (default: from admin.listen)")
	tok := fs.String("token", os.Getenv("PIPELETTE_TOKEN"), "an API token (default $PIPELETTE_TOKEN; none: a temporary one)")
	var pos []string
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return err
		}
		args = fs.Args()
		if len(args) > 0 {
			pos, args = append(pos, args[0]), args[1:]
		}
	}
	cfg, err := load(*c)
	if err != nil {
		return err
	}
	if *base == "" {
		if cfg.Admin.Listen == "" {
			return errors.New("sessions: the admin UI is off (admin.listen): give -url")
		}
		*base = "http://" + localAddr(cfg.Admin.Listen)
	}
	*base = strings.TrimSuffix(*base, "/")
	ctx := context.Background()
	if *tok == "" {
		secret, done, err := tempToken(ctx, dbFile(cfg.StateDir), sub == "list")
		if err != nil {
			return err
		}
		defer done()
		*tok = secret
	}
	api := &apiClient{base: *base, token: *tok}

	switch sub {
	case "list":
		return listSessions(api, pos, out)
	case "watch", "close":
		if len(pos) != 1 {
			return fmt.Errorf("sessions %s ID", sub)
		}
		if sub == "close" {
			if err := api.do("DELETE", "/api/sessions/"+url.PathEscape(pos[0]), nil); err != nil {
				return err
			}
			fmt.Fprintf(out, "session %s closed\n", pos[0])
			return nil
		}
		return api.watch(pos[0], out)
	}
	return fmt.Errorf("sessions: unknown %q: list, watch or close", sub)
}

// localAddr is admin.listen as an address to connect to: a wildcard host
// is this machine.
func localAddr(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return listen
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// tempToken makes an API token for this call and returns a function that
// removes it.
func tempToken(ctx context.Context, db string, readOnly bool) (string, func(), error) {
	if err := sameOwner(db); err != nil {
		return "", nil, fmt.Errorf("%w (or give -token)", err)
	}
	st, _, err := store.Open(ctx, db)
	if err != nil {
		return "", nil, err
	}
	b := make([]byte, 4)
	rand.Read(b)
	scope := store.ScopeFull
	if readOnly {
		scope = store.ScopeRead
	}
	t, secret, err := st.AddToken(ctx, "cli-"+hex.EncodeToString(b), scope)
	if err != nil {
		st.Close()
		return "", nil, err
	}
	return secret, func() {
		st.DeleteToken(context.Background(), t.ID)
		st.Close()
	}, nil
}

type apiClient struct {
	base, token string
}

func (a *apiClient) do(method, path string, out any) error {
	req, err := http.NewRequest(method, a.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		var e struct{ Message string }
		if json.Unmarshal(body, &e) == nil && e.Message != "" {
			return fmt.Errorf("%s: %s", resp.Status, e.Message)
		}
		return errors.New(resp.Status)
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}

type cliSession struct {
	ID       uint64
	Terminal string
	Server   string
	Protocol string
	User     string
	Remote   string
	Term     string
	Cols     int
	Rows     int
	Started  time.Time
}

func listSessions(api *apiClient, servers []string, out io.Writer) error {
	var all []struct {
		ID    int64
		Name  string
		State string
	}
	if err := api.do("GET", "/api/listeners", &all); err != nil {
		return err
	}
	want := map[string]bool{}
	for _, s := range servers {
		want[s] = true
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSERVER\tPROTO\tUSER\tFROM\tTERM\tSIZE\tSINCE")
	for _, l := range all {
		if (len(want) > 0 && !want[l.Name]) || l.State != "running" {
			continue
		}
		delete(want, l.Name)
		var ss []cliSession
		if err := api.do("GET", fmt.Sprintf("/api/listeners/%d/sessions", l.ID), &ss); err != nil {
			return err
		}
		for _, s := range ss {
			id := fmt.Sprint(s.ID)
			from := s.Remote
			if s.Terminal != "" {
				from += " (admin terminal)"
				if s.ID == 0 {
					id = "-"
				}
			}
			user := s.User
			if user == "" {
				user = "-"
			}
			fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%dx%d\t%s\n", id, l.Name, s.Protocol, user, from, s.Term, s.Cols, s.Rows,
				time.Since(s.Started).Round(time.Second))
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	for s := range want {
		return fmt.Errorf("no running server named %s", s)
	}
	return nil
}

// watch copies what the session shows its client to out until it ends.
func (a *apiClient) watch(id string, out io.Writer) error {
	u, err := url.Parse(a.base)
	if err != nil {
		return err
	}
	scheme := "ws"
	if u.Scheme == "https" {
		scheme = "wss"
	}
	cfg, err := websocket.NewConfig(fmt.Sprintf("%s://%s/api/sessions/%s/watch", scheme, u.Host, url.PathEscape(id)), a.base)
	if err != nil {
		return err
	}
	cfg.Header = http.Header{"Authorization": {"Bearer " + a.token}}
	ws, err := websocket.DialConfig(cfg)
	if err != nil {
		return fmt.Errorf("watch %s: no such live session, or refused (%v)", id, err)
	}
	defer ws.Close()
	for {
		var frame []byte
		if err := websocket.Message.Receive(ws, &frame); err != nil {
			return nil
		}
		if bytes.HasPrefix(frame, []byte(`{"t":"x"`)) {
			var m struct{ Reason string }
			json.Unmarshal(frame, &m)
			fmt.Fprintf(os.Stderr, "\r\n[%s]\r\n", m.Reason)
			return nil
		}
		out.Write(frame)
	}
}
