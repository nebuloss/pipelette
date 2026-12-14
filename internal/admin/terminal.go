package admin

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strconv"

	"golang.org/x/net/websocket"

	"github.com/nebuloss/pipelette/internal/admin/termclient"
	"github.com/nebuloss/pipelette/internal/auth"
	"github.com/nebuloss/pipelette/internal/server"
)

// termMsg is what the browser sends on the terminal's WebSocket, as text
// frames: typed data ("d") or a new size ("r"). The server sends the
// terminal's output as binary frames, and one text frame {"t":"x",
// "reason":...} when the session ends.
type termMsg struct {
	T    string `json:"t"`
	D    string `json:"d,omitempty"`
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// terminal connects the admin UI's terminal to a running server:
// GET /api/listeners/{id}/terminal?cols=&rows=, upgraded to a WebSocket.
// The connection is made inside the process (server.Connect), from the
// browser's address, and spoken to with the server's protocol's client.
func (a *Admin) terminal(w http.ResponseWriter, r *http.Request) error {
	// A WebSocket is a GET that changes things: only from the admin UI.
	if crossSite(r) || r.Header.Get("Origin") == "" {
		writeError(w, http.StatusForbidden, "cross_site", "request from another site refused")
		return nil
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	l, err := a.ctl.Listener(r.Context(), id)
	if err != nil {
		return err
	}
	size := termclient.Size{Cols: clamp(r.URL.Query().Get("cols"), 80), Rows: clamp(r.URL.Query().Get("rows"), 24)}
	var remote net.Addr = &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)}
	if ap, err := net.ResolveTCPAddr("tcp", r.RemoteAddr); err == nil {
		remote = ap
	}
	// ?account=<id>: signed in as one of the server's accounts already.
	user := ""
	if s := r.URL.Query().Get("account"); s != "" {
		id, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return &badRequest{msg: "account: not an id"}
		}
		acc, err := a.ctl.Account(r.Context(), id)
		if err != nil {
			return err
		}
		if acc.Listener != l.ID {
			return &badRequest{msg: "that account is not one of this server's"}
		}
		user = acc.Name
		remote = &auth.SignedInAddr{Addr: remote, User: user}
	}
	conn, err := a.ctl.Connect(l.Name, remote)
	switch {
	case errors.Is(err, server.ErrNotRunning), errors.Is(err, server.ErrFull):
		writeError(w, http.StatusConflict, "unavailable", err.Error())
		return nil
	case err != nil:
		return err
	}
	a.log.Info("admin terminal", "listener", l.Name, "remote", r.RemoteAddr)

	ws := websocket.Server{
		// The origin was checked above, against the Host.
		Handshake: func(*websocket.Config, *http.Request) error { return nil },
		Handler: func(ws *websocket.Conn) {
			defer ws.Close()
			ws.PayloadType = websocket.BinaryFrame
			input := make(chan []byte, 16)
			resize := make(chan termclient.Size, 4)
			done := make(chan struct{})
			defer close(done)
			go func() {
				defer close(input)
				for {
					var m termMsg
					if err := websocket.JSON.Receive(ws, &m); err != nil {
						return
					}
					switch m.T {
					case "d":
						select {
						case input <- []byte(m.D):
						case <-done:
							return
						}
					case "r":
						select {
						case resize <- termclient.Size{Cols: clampInt(m.Cols, 80), Rows: clampInt(m.Rows, 24)}:
						default:
						}
					}
				}
			}()
			err := termclient.Run(r.Context(), l.Proto, conn, termclient.Term{
				Input:  input,
				Resize: resize,
				Size:   size,
				User:   user,
				Output: func(b []byte) error { return websocket.Message.Send(ws, b) },
			})
			reason := "connection closed"
			if err != nil {
				reason = err.Error()
			}
			end, _ := json.Marshal(map[string]string{"t": "x", "reason": reason})
			websocket.Message.Send(ws, string(end))
		},
	}
	ws.ServeHTTP(w, r)
	conn.Close()
	return nil
}

func clamp(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return clampInt(n, def)
}

// clampInt keeps a terminal dimension sane.
func clampInt(n, def int) int {
	switch {
	case n <= 0:
		return def
	case n > 1000:
		return 1000
	}
	return n
}
