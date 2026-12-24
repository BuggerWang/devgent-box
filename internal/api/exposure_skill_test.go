package api

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/BuggerWang/devgent-box/internal/mcp"
	"github.com/BuggerWang/devgent-box/internal/store"
)

func TestRenderDynamicSkill_AllModesAndAssets(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for _, alias := range []string{"闻道开发", "闻道线上", "阿里云1", "超星云1", "超星云3"} {
		if _, err := st.CreateDatabase(store.DatabaseConfig{
			Alias:    alias,
			Kind:     "postgres",
			Host:     "127.0.0.1",
			Port:     5432,
			ReadOnly: alias != "闻道开发",
		}); err != nil {
			t.Fatal(err)
		}
	}

	mcpSrv := mcp.NewServer(st, nil, nil, nil, nil)
	apiSrv := &Server{store: st, mcpServer: mcpSrv}

	for _, tc := range []struct {
		mode        string
		mustContain []string
		mustNotHave []string
	}{
		{
			mode:        "compact",
			mustContain: []string{"超星云3", "闻道开发", "`compact` mode", "db(action=", "skip `project_context`"},
			mustNotHave: []string{"Three-stage lossless wire pipeline", "NEVER"},
		},
		{
			mode:        "router",
			mustContain: []string{"超星云3", "`router` mode", "hub_search_tools", "hub_call_tool"},
			mustNotHave: []string{"Three-stage lossless wire pipeline", "NEVER"},
		},
		{
			mode:        "adaptive",
			mustContain: []string{"超星云3", "`adaptive` mode", "`db_query`", "`db_execute`"},
			mustNotHave: []string{"Three-stage lossless wire pipeline", "NEVER"},
		},
		{
			mode:        "full",
			mustContain: []string{"超星云3", "`full` mode", "`db_query`"},
			mustNotHave: []string{"Three-stage lossless wire pipeline", "NEVER"},
		},
	} {
		if _, err := st.SaveMCPExposureSettings(store.MCPExposureSettings{Mode: tc.mode}); err != nil {
			t.Fatal(err)
		}
		out := apiSrv.renderDynamicSkill()
		for _, want := range tc.mustContain {
			if !strings.Contains(out, want) {
				t.Errorf("mode=%s SKILL.md missing %q:\n%s", tc.mode, want, out)
			}
		}
		for _, forbid := range tc.mustNotHave {
			if strings.Contains(out, forbid) {
				t.Errorf("mode=%s SKILL.md unexpectedly contained %q:\n%s", tc.mode, forbid, out)
			}
		}
		lines := strings.Count(out, "\n")
		if lines > 35 {
			t.Errorf("mode=%s SKILL.md too verbose (%d lines > 35):\n%s", tc.mode, lines, out)
		}
	}
}
