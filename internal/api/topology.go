package api

import (
	"testing"

	"github.com/BuggerWang/devgent-box/internal/telemetry"
)

// notifyMCPCatalogChanged informs live connected MCP Agents (via GET /mcp SSE notifications/tools/list_changed),
// Web Console listeners, and (outside unit tests) refreshes linked clients' SKILL.md so asset trigger aliases stay current.
func (s *Server) notifyMCPCatalogChanged() {
	if s.mcpServer != nil {
		s.mcpServer.NotifyToolsChanged()
	}
	if s.bus != nil {
		s.bus.Publish(telemetry.Event{Type: "mcp_tools_changed", Payload: map[string]bool{"changed": true}})
	}
	if !testing.Testing() && s.linker != nil && s.store != nil {
		skillMD := s.renderDynamicSkill()
		customs := s.customAgentSpecs()
		go func() {
			_, _ = s.linker.SyncAllLinkedSkills(skillMD, customs)
		}()
	}
}

// invalidateDatabaseAndNotify evicts pooled DB/Redis/Mongo sockets, clears L1/L2 metadata cache,
// and broadcasts catalog changes (e.g. read-only vs writable db_execute tool visibility).
func (s *Server) invalidateDatabaseAndNotify(dbID string) {
	if dbID != "" {
		if s.db != nil {
			s.db.InvalidateDB(dbID)
		}
		if s.store != nil {
			_ = s.store.ClearDBMetadataCache(dbID)
		}
	}
	s.notifyMCPCatalogChanged()
}

// invalidateServerCascadeAndNotify evicts the target SSH host, all transitive descendant jump-hosts,
// and every pooled DB/Redis/Mongo/Search socket routed through those SSH tunnels.
func (s *Server) invalidateServerCascadeAndNotify(hostID string) {
	if hostID != "" {
		var affected []string
		if s.ssh != nil {
			affected = s.ssh.InvalidateHostCascade(hostID)
		} else {
			affected = []string{hostID}
		}
		if s.db != nil {
			s.db.InvalidateByTunnelHosts(affected)
		}
		if s.search != nil {
			s.search.InvalidateByTunnelHosts(affected)
		}
	}
	s.notifyMCPCatalogChanged()
}

// invalidateEphemeralCascade evicts both direct DB pools (when id is a DB ID) and transitive SSH
// tunnel pools (when id is an SSH bastion host ID).
func (s *Server) invalidateEphemeralCascade(id string) {
	if id == "" {
		return
	}
	if s.db != nil {
		s.db.InvalidateDB(id)
	}
	var affected []string
	if s.ssh != nil {
		affected = s.ssh.InvalidateHostCascade(id)
	} else {
		affected = []string{id}
	}
	if s.db != nil {
		s.db.InvalidateByTunnelHosts(affected)
	}
	if s.search != nil {
		s.search.InvalidateByTunnelHosts(affected)
	}
}
