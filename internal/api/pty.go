package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/coder/websocket"
	"golang.org/x/crypto/ssh"
)

type ptyResizeMsg struct {
	Type string `json:"type"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
	Data string `json:"data"`
}

func (s *Server) handleSSHPTY(w http.ResponseWriter, r *http.Request) {
	// Strict CSWSH protection: only accept loopback browser origins for interactive SSH PTY
	if origin := r.Header.Get("Origin"); origin != "" && !isAllowedLocalOrigin(origin) {
		writeErr(w, http.StatusForbidden, "cross-origin WebSocket PTY denied")
		return
	}

	id := r.PathValue("id")
	host, err := s.store.GetSSHHostWithSecret(id)
	if err != nil || host == nil {
		writeErr(w, http.StatusNotFound, "SSH host not found")
		return
	}

	wsConn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: []string{"127.0.0.1:*", "localhost:*", "[::1]:*", "127.0.0.1", "localhost", "[::1]"},
	})
	if err != nil {
		return
	}
	defer wsConn.CloseNow()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	client, _, err := s.ssh.DialHost(ctx, host)
	if err != nil {
		_ = wsConn.Write(ctx, websocket.MessageText, []byte("\r\n\x1b[31m[SSH connect failed] "+err.Error()+"\x1b[0m\r\n"))
		return
	}
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		_ = wsConn.Write(ctx, websocket.MessageText, []byte("\r\n\x1b[31m[SSH session failed] "+err.Error()+"\x1b[0m\r\n"))
		return
	}
	defer sess.Close()

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty("xterm-256color", 28, 100, modes); err != nil {
		_ = wsConn.Write(ctx, websocket.MessageText, []byte("\r\n\x1b[31m[PTY request failed] "+err.Error()+"\x1b[0m\r\n"))
		return
	}

	stdin, err := sess.StdinPipe()
	if err != nil {
		return
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		return
	}

	if err := sess.Shell(); err != nil {
		_ = wsConn.Write(ctx, websocket.MessageText, []byte("\r\n\x1b[31m[Shell start failed] "+err.Error()+"\x1b[0m\r\n"))
		return
	}

	pumpOut := func(rd io.Reader) {
		buf := make([]byte, 4096)
		for {
			n, rerr := rd.Read(buf)
			if n > 0 {
				if werr := wsConn.Write(ctx, websocket.MessageText, buf[:n]); werr != nil {
					cancel()
					return
				}
			}
			if rerr != nil {
				cancel()
				return
			}
		}
	}
	go pumpOut(stdout)
	go pumpOut(stderr)

	for {
		_, data, rerr := wsConn.Read(ctx)
		if rerr != nil {
			break
		}
		var msg ptyResizeMsg
		if len(data) > 0 && data[0] == '{' && json.Unmarshal(data, &msg) == nil && msg.Type != "" {
			switch msg.Type {
			case "resize":
				if msg.Cols > 0 && msg.Rows > 0 {
					_ = sess.WindowChange(msg.Rows, msg.Cols)
				}
			case "input":
				_, _ = stdin.Write([]byte(msg.Data))
			}
			continue
		}
		_, _ = stdin.Write(data)
	}
}
