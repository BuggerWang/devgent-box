package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	extconn "github.com/BuggerWang/devgent-box/internal/connectors/ext"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) handleInspectClientInventory(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	inv, err := s.linker.InspectClient(clientID, s.customAgentSpecs())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	// Mark MCP servers already adopted in Devgent Box upstream pool
	if upstreams, uerr := s.store.ListUpstreamMCPs(); uerr == nil {
		existing := map[string]bool{}
		for _, u := range upstreams {
			existing[strings.ToLower(u.Alias)] = true
			existing[strings.ToLower(extconn.SanitizeSegment(u.Alias))] = true
		}
		for i := range inv.MCPServers {
			name := inv.MCPServers[i].Name
			if existing[strings.ToLower(name)] || existing[strings.ToLower(extconn.SanitizeSegment(name))] {
				inv.MCPServers[i].AlreadyInGateway = true
			}
		}
	}
	writeJSON(w, http.StatusOK, inv)
}

func (s *Server) handleToggleClientMCP(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	var in struct {
		ServerName string `json:"server_name"`
		Enabled    bool   `json:"enabled"`
	}
	if err := decodeJSON(r, &in); err != nil || strings.TrimSpace(in.ServerName) == "" {
		writeErr(w, http.StatusBadRequest, "server_name is required")
		return
	}
	if err := s.linker.ToggleClientMCP(clientID, in.ServerName, in.Enabled, s.customAgentSpecs()); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleAdoptClientMCP(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("id")
	var in struct {
		ServerName      string `json:"server_name"`
		DisableInClient bool   `json:"disable_in_client"`
		ExposeMode      string `json:"expose_mode"` // direct | lazy
	}
	if err := decodeJSON(r, &in); err != nil || strings.TrimSpace(in.ServerName) == "" {
		writeErr(w, http.StatusBadRequest, "server_name is required")
		return
	}
	payload, err := s.linker.ExtractClientMCPForAdoption(clientID, in.ServerName, s.customAgentSpecs())
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	alias := extconn.SanitizeSegment(payload.Name)
	if alias == "" {
		alias = "mcp_" + strings.ToLower(clientID)
	}
	expose := in.ExposeMode
	if expose != "lazy" {
		expose = "direct"
	}

	created, err := s.store.CreateUpstreamMCP(store.UpstreamMCP{
		Alias:      alias,
		Transport:  payload.Transport,
		URL:        payload.URL,
		Command:    payload.Command,
		Args:       payload.Args,
		Headers:    payload.Headers,
		Env:        payload.Env,
		Enabled:    true,
		ExposeMode: expose,
		TimeoutMs:  20000,
		Note:       fmt.Sprintf("一键收纳自 %s (%s)", clientID, payload.Name),
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("收纳到网关失败（可能别名 %q 已存在）: %v", alias, err))
		return
	}

	disabledOK := false
	if in.DisableInClient {
		if terr := s.linker.ToggleClientMCP(clientID, in.ServerName, false, s.customAgentSpecs()); terr == nil {
			disabledOK = true
		}
	}

	// Best-effort async tool discovery so newly adopted upstream tools populate immediately
	if s.ext != nil {
		go func(id string) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if cfg, gerr := s.store.GetUpstreamMCPWithSecrets(id); gerr == nil && cfg != nil {
				_, _ = s.ext.SyncUpstreamMCP(ctx, cfg)
			}
		}(created.ID)
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":                 true,
		"upstream":           created,
		"disabled_in_client": disabledOK,
	})
}
