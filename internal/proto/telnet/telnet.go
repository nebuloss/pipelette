package telnet

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/login"
	"github.com/nebuloss/pipelette/internal/plugin"
	"github.com/nebuloss/pipelette/internal/session"
)

// The answer to AYT is a text users see: a resource.
//
//go:embed res/text/ayt.txt
var aytText string

var aytReply = strings.TrimSpace(aytText)

// Config is the listener's "options".
type Config struct {
	// Login asks for a name and password (default true).
	Login *bool `json:"login,omitempty"`
	// User is the name sessions run as when Login is false (default
	// DefaultUser); no account is needed.
	User string `json:"user,omitempty"`
	// Banner is sent before the login prompt.
	Banner string `json:"banner,omitempty"`
	// Offer lists the options the server proposes at connection, by
	// name or alias; absent means DefaultOffer(), an empty list means
	// none. Options not offered are still accepted when the client asks,
	// if the option allows it.
	Offer []string `json:"offer,omitempty"`
	// Linemode offers LINEMODE (RFC 1184) and TOGGLE-FLOW-CONTROL, to
	// test clients' local line editing (default false).
	Linemode bool `json:"linemode,omitempty"`
	// NegotiationTimeoutMS is how long the server waits for answers to
	// its offers before the login prompt, so TERM and USER are known
	// (default 1000; 0 does not wait).
	NegotiationTimeoutMS *int `json:"negotiation_timeout_ms,omitempty"`
	// IndFile is how a 3270 terminal's IND$FILE transfers go: "auto"
	// (default: DFT when the terminal's query reply has a DDM reply,
	// else CUT), "dft" or "cut".
	IndFile string `json:"ind_file,omitempty"`
	// PrintRepeatS sends a 5250 printer session its test job again every
	// so many seconds (default 0: once, at the start).
	PrintRepeatS int `json:"print_repeat_s,omitempty"`
}

// MaxPrintRepeat bounds print_repeat_s: a day.
const MaxPrintRepeat = 24 * time.Hour

// IndFileModes are the values of ind_file.
var IndFileModes = []string{"auto", "dft", "cut"}

// DefaultNegotiationTimeout is used when the listener does not set one.
const DefaultNegotiationTimeout = time.Second

// MaxNegotiationTimeout bounds negotiation_timeout_ms.
const MaxNegotiationTimeout = time.Minute

// optionsJSON describes the options for the admin UI.
//
//go:embed res/options.json
var optionsJSON []byte

func init() {
	plugin.Protocols.Register(plugin.Info{
		Name:    "telnet",
		Summary: "terminal sessions over telnet, with its options negotiated",
		Specs: []plugin.Spec{
			{ID: "RFC 854", Title: "Telnet Protocol Specification"},
			{ID: "RFC 855", Title: "Telnet Option Specifications"},
			{ID: "RFC 1143", Title: "The Q Method of Implementing TELNET Option Negotiation"},
		},
		Maturity: plugin.Experimental,
		Options:  plugin.MustFields(optionsJSON),
		Auth:     []plugin.AuthMethod{plugin.AuthPassword},
		Server:   &plugin.ServerMeta{Title: "Telnet", Group: plugin.ServeTerminal, Port: 2323, Emulation: true, ReportsTerm: true},
	}, New)
}

// DefaultUser is the session name when there is no login.
const DefaultUser = "guest"

type handler struct {
	cfg     Config
	env     plugin.Env
	offers  []Option
	timeout time.Duration
}

// New builds a telnet handler, validating every option.
func New(raw json.RawMessage, env plugin.Env) (plugin.Handler, error) {
	cfg := Config{}
	if err := plugin.DecodeOptions(raw, &cfg); err != nil {
		return nil, err
	}
	if cfg.Login != nil && !*cfg.Login {
		if cfg.User == "" {
			cfg.User = DefaultUser
		}
	} else if cfg.User != "" {
		return nil, errors.New(`"user" is only used with "login": false`)
	}
	h := &handler{cfg: cfg, env: env, timeout: DefaultNegotiationTimeout}
	if t := cfg.NegotiationTimeoutMS; t != nil {
		h.timeout = time.Duration(*t) * time.Millisecond
		if *t < 0 || h.timeout > MaxNegotiationTimeout {
			return nil, fmt.Errorf("negotiation_timeout_ms %d: must be between 0 and %d", *t, MaxNegotiationTimeout.Milliseconds())
		}
	}
	switch cfg.IndFile {
	case "":
		cfg.IndFile = "auto"
	case "auto", "dft", "cut":
	default:
		return nil, fmt.Errorf("ind_file %q: must be one of %s", cfg.IndFile, strings.Join(IndFileModes, ", "))
	}
	if cfg.PrintRepeatS < 0 || cfg.PrintRepeatS > int(MaxPrintRepeat/time.Second) {
		return nil, fmt.Errorf("print_repeat_s %d: must be between 0 and %d", cfg.PrintRepeatS, int(MaxPrintRepeat.Seconds()))
	}
	names := cfg.Offer
	if names == nil {
		names = DefaultOffer()
		if len(names) == 0 {
			// The options live in opts/: without it the server could
			// not even echo.
			return nil, errors.New("no telnet option is registered (import internal/proto/telnet/opts)")
		}
	}
	if cfg.Linemode {
		names = append(append([]string(nil), names...), "linemode", "toggle-flow-control")
	}
	seen := map[byte]bool{}
	for _, n := range names {
		o, info, err := LookupName(n)
		if err != nil {
			return nil, fmt.Errorf("offer: %w", err)
		}
		if o.Refused != "" {
			return nil, fmt.Errorf("offer: telnet option %s cannot be offered: %s", info.Name, o.Refused)
		}
		if !o.OfferUs && !o.OfferHim {
			return nil, fmt.Errorf("offer: telnet option %s is only enabled at the client's request", info.Name)
		}
		if seen[o.Code] {
			if cfg.Linemode && (o.Code == OptLinemode || o.Code == OptLFlow) {
				continue
			}
			return nil, fmt.Errorf("offer: telnet option %s listed twice", info.Name)
		}
		seen[o.Code] = true
		h.offers = append(h.offers, o)
	}
	return h, nil
}

func (h *handler) Serve(ctx context.Context, nc net.Conn) error {
	c := newConn(nc, h.offers)
	s := h.env.NewSession(session.Params{
		Protocol: "telnet",
		Local:    nc.LocalAddr(),
		Remote:   nc.RemoteAddr(),
		Output:   c.w,
	})
	defer s.Close("backend ended")
	// The NVT default: the client echoes until ECHO is agreed (RFC 857).
	s.LD().SetServerEcho(false)
	c.attach(s)
	s.LD().OnIdle(c.idle)
	go c.read()

	c.offer(h.offers)
	h.wait(ctx, c)
	// A block-mode terminal (3270, 5250) is served by its application,
	// not the line discipline and a backend.
	if name, m, ok := c.blockMode(); ok {
		c.log.Info("The telnet client is a block-mode terminal", "mode", name, "term", s.RequestedTerm())
		s.SetFact("telnet.mode", name)
		login := h.cfg.Login == nil || *h.cfg.Login
		return m.Serve(ctx, c, h.env, BlockOptions{Login: login, User: h.cfg.User, IndFile: h.cfg.IndFile,
			PrintRepeat: time.Duration(h.cfg.PrintRepeatS) * time.Second})
	}

	var u auth.User
	if h.cfg.Login == nil || *h.cfg.Login {
		var err error
		// RFC 1572 USER: only the password is asked.
		name := strings.TrimSpace(s.Env()["USER"])
		u, err = h.env.Logon(ctx, s, login.Options{Banner: h.cfg.Banner, User: name})
		if err != nil {
			return err
		}
	} else {
		// No login: no account either. The session runs as this name and
		// lands where the server says (its backend, else the default).
		u = auth.User{Name: h.cfg.User}
		s.SetUser(u.Name)
		if h.cfg.Banner != "" {
			fmt.Fprint(s, h.cfg.Banner)
		}
	}
	return h.env.RunBackend(ctx, s, u)
}

// wait gives the client the negotiation timeout to answer the offers
// (and to finish TERMINAL-TYPE cycling, NEW-ENVIRON...), so the login
// dialog knows TERM and USER.
func (h *handler) wait(ctx context.Context, c *Conn) {
	if h.timeout <= 0 {
		return
	}
	t := time.NewTimer(h.timeout)
	defer t.Stop()
	for !c.settled() {
		select {
		case <-c.kick:
		case <-t.C:
			c.log.Info("Telnet negotiation timed out; going on", "after", h.timeout)
			return
		case <-ctx.Done():
			return
		case <-c.s.Done():
			return
		}
	}
}
