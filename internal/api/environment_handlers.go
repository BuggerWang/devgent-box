package api

import (
	"net/http"
	"strings"

	"github.com/BuggerWang/devgent-box/internal/engine/toolchain"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func (s *Server) registerEnvironmentRoutes() {
	// Orthogonal Guardrail Policy Profiles (builtin presets + user custom templates)
	s.mux.HandleFunc("GET /api/policy-profiles", s.handleListPolicyProfiles)
	s.mux.HandleFunc("POST /api/policy-profiles", s.handleUpsertPolicyProfile)
	s.mux.HandleFunc("PUT /api/policy-profiles/{id}", s.handleUpdatePolicyProfile)
	s.mux.HandleFunc("DELETE /api/policy-profiles/{id}", s.handleDeletePolicyProfile)

	// Host Multi-Language Toolchains Pool & 1-Click Auto-Discovery
	s.mux.HandleFunc("GET /api/toolchains", s.handleListToolchains)
	s.mux.HandleFunc("POST /api/toolchains", s.handleUpsertToolchain)
	s.mux.HandleFunc("PUT /api/toolchains/{id}", s.handleUpdateToolchain)
	s.mux.HandleFunc("DELETE /api/toolchains/{id}", s.handleDeleteToolchain)
	s.mux.HandleFunc("POST /api/toolchains/scan", s.handleScanToolchains)

	// Workspace Polymorphic Environments, Inheritance, Atomic Clone & Read-Only Compare
	s.mux.HandleFunc("GET /api/workspaces/{id}/environments", s.handleListEnvironments)
	s.mux.HandleFunc("POST /api/workspaces/{id}/environments", s.handleCreateEnvironment)
	s.mux.HandleFunc("GET /api/workspaces/{id}/environments/compare", s.handleCompareEnvironments)
	s.mux.HandleFunc("PUT /api/environments/{envId}", s.handleUpdateEnvironment)
	s.mux.HandleFunc("DELETE /api/environments/{envId}", s.handleDeleteEnvironment)
	s.mux.HandleFunc("POST /api/environments/{envId}/activate", s.handleActivateEnvironment)
	s.mux.HandleFunc("POST /api/environments/{envId}/clone", s.handleCloneEnvironment)

	// Polymorphic Environment Mounts (datastore | workload | toolchain | env_group)
	s.mux.HandleFunc("POST /api/environments/{envId}/mounts", s.handleUpsertEnvironmentMount)
	s.mux.HandleFunc("PUT /api/environment-mounts/{mountId}", s.handleUpdateEnvironmentMount)
	s.mux.HandleFunc("DELETE /api/environment-mounts/{mountId}", s.handleDeleteEnvironmentMount)
	s.registerEnvAndTaskV2Routes()
}

func (s *Server) handleListPolicyProfiles(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListPolicyProfiles()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleUpsertPolicyProfile(w http.ResponseWriter, r *http.Request) {
	var body store.PolicyProfile
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertPolicyProfile(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdatePolicyProfile(w http.ResponseWriter, r *http.Request) {
	var body store.PolicyProfile
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.ID = r.PathValue("id")
	saved, err := s.store.UpsertPolicyProfile(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeletePolicyProfile(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeletePolicyProfile(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleListToolchains(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListToolchains()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleUpsertToolchain(w http.ResponseWriter, r *http.Request) {
	var body store.ToolchainRecord
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.store.UpsertToolchain(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Server) handleUpdateToolchain(w http.ResponseWriter, r *http.Request) {
	var body store.ToolchainRecord
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.ID = r.PathValue("id")
	saved, err := s.store.UpsertToolchain(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleDeleteToolchain(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteToolchain(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleScanToolchains(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkspaceID string `json:"workspace_id"`
	}
	_ = decodeJSON(r, &body)

	var wsPaths []string
	if wss, err := s.store.ListWorkspaces(); err == nil {
		for _, ws := range wss {
			if body.WorkspaceID == "" || ws.ID == body.WorkspaceID {
				wsPaths = append(wsPaths, ws.Path)
			}
		}
	}
	found := toolchain.Discover(wsPaths...)
	synced, err := s.store.SyncDiscoveredToolchains(found)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scanned":    len(found),
		"toolchains": synced,
	})
}

func (s *Server) handleListEnvironments(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	items, err := s.store.ListResolvedEnvironments(wsID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleCreateEnvironment(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	var body store.Environment
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.WorkspaceID = wsID
	created, err := s.store.CreateEnvironment(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if body.IsActive {
		s.notifyMCPCatalogChanged()
	}
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleUpdateEnvironment(w http.ResponseWriter, r *http.Request) {
	var body store.Environment
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.ID = r.PathValue("envId")
	updated, err := s.store.UpdateEnvironment(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteEnvironment(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteEnvironment(r.PathValue("envId")); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleActivateEnvironment(w http.ResponseWriter, r *http.Request) {
	activated, err := s.store.ActivateEnvironment(r.PathValue("envId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, activated)
}

func (s *Server) handleCloneEnvironment(w http.ResponseWriter, r *http.Request) {
	envID := r.PathValue("envId")
	srcEnv, err := s.store.GetEnvironment(envID)
	if err != nil || srcEnv == nil {
		writeErr(w, http.StatusNotFound, "source environment not found")
		return
	}
	var params store.CloneEnvironmentParams
	if err := decodeJSON(r, &params); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cloned, err := s.store.CloneEnvironment(srcEnv.WorkspaceID, envID, params)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if params.Activate {
		s.notifyMCPCatalogChanged()
	}
	writeJSON(w, http.StatusCreated, cloned)
}

func (s *Server) handleCompareEnvironments(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("id")
	a := strings.TrimSpace(r.URL.Query().Get("a"))
	b := strings.TrimSpace(r.URL.Query().Get("b"))
	if a == "" || b == "" {
		writeErr(w, http.StatusBadRequest, "query parameters 'a' and 'b' are required")
		return
	}
	cmp, err := s.store.CompareEnvironments(wsID, a, b)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cmp)
}

func (s *Server) handleUpsertEnvironmentMount(w http.ResponseWriter, r *http.Request) {
	var body store.EnvironmentMount
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.EnvID = r.PathValue("envId")
	if body.ID == "" {
		body.Enabled = true
	}
	resolved, err := s.store.UpsertEnvironmentMount(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, resolved)
}

func (s *Server) handleUpdateEnvironmentMount(w http.ResponseWriter, r *http.Request) {
	mountID := r.PathValue("mountId")
	existing, err := s.store.GetEnvironmentMount(mountID)
	if err != nil || existing == nil {
		writeErr(w, http.StatusNotFound, "environment mount not found")
		return
	}
	var body store.EnvironmentMount
	if err := decodeJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	body.ID = mountID
	body.EnvID = existing.EnvID
	resolved, err := s.store.UpsertEnvironmentMount(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, resolved)
}

func (s *Server) handleDeleteEnvironmentMount(w http.ResponseWriter, r *http.Request) {
	resolved, err := s.store.DeleteEnvironmentMount(r.PathValue("mountId"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.notifyMCPCatalogChanged()
	writeJSON(w, http.StatusOK, resolved)
}
