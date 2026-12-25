package memory

import "time"

// RawTurn represents a normalized user or assistant message extracted from a local Agent log.
type RawTurn struct {
	Index     int
	Role      string // "user" | "assistant"
	Content   string
	Timestamp time.Time
}

// ParsedSession is the normalized output of a SessionCollector for one log file.
type ParsedSession struct {
	ExternalID string
	Client     string // claude_code | codex | antigravity | pi | gemini_cli
	Title      string
	WorkDir    string
	UpdatedAt  time.Time
	Turns      []RawTurn
}

// SessionCollector implements read-only parsing for a specific local AI Agent client.
type SessionCollector interface {
	ClientID() string
	DisplayName() string
	DriverKind() string // jsonl | json | sqlite | markdown
	Roots() []string
	DetectFiles() []string
	ParseFile(path string, fromOffset int64, startIndex int) (sessions []ParsedSession, nextOffset int64, err error)
}

// SourceStatus reports detection and indexing health for each local Agent collector.
type SourceStatus struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Driver       string   `json:"driver"`
	Roots        []string `json:"roots"`
	Detected     bool     `json:"detected"`
	FilesFound   int      `json:"files_found"`
	SessionCount int      `json:"session_count"`
}

// SessionSummary is the lightweight list row for the Memory Workbench and MCP recall.
type SessionSummary struct {
	ID          string `json:"id"`
	Client      string `json:"client"`
	ExternalID  string `json:"external_id"`
	WorkspaceID string `json:"workspace_id"`
	WorkDir     string `json:"work_dir"`
	Title       string `json:"title"`
	MsgCount    int    `json:"msg_count"`
	Starred     bool   `json:"starred"`
	Preview     string `json:"preview,omitempty"`
	UpdatedAt   string `json:"updated_at"`
}

// MessageRow is a stored conversation turn with stable provenance anchor (session_id#msg_index).
type MessageRow struct {
	ID        int64  `json:"id"`
	SessionID string `json:"session_id"`
	MsgIndex  int    `json:"msg_index"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Timestamp string `json:"ts"`
}

// MemoryEntry is a curated, traceable decision/fact/rule/open_question linked to a conversation source.
type MemoryEntry struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	Scope         string `json:"scope"`  // global | project
	Kind          string `json:"kind"`   // decision | fact | rule | open_question
	Status        string `json:"status"` // proposed | confirmed | to_verify | superseded
	Title         string `json:"title"`
	Content       string `json:"content"`
	SourceSession string `json:"source_session"`
	SourceMsgIdx  int    `json:"source_msg_idx"`
	SupersededBy  string `json:"superseded_by"`
	UpdatedAt     string `json:"updated_at"`
	CreatedAt     string `json:"created_at"`
}

// SearchHit represents a single matched message snippet from FTS5 / hybrid search.
type SearchHit struct {
	SessionID    string `json:"session_id"`
	SessionTitle string `json:"session_title"`
	Client       string `json:"client"`
	WorkspaceID  string `json:"workspace_id"`
	WorkDir      string `json:"work_dir"`
	MsgIndex     int    `json:"msg_index"`
	Role         string `json:"role"`
	Snippet      string `json:"snippet"`
	Timestamp    string `json:"ts"`
	Anchor       string `json:"anchor"` // e.g. "ses_xxx#12"
}

// RecallRequest configures token-budgeted, processId-deduplicated recall for MCP Agents.
type RecallRequest struct {
	Query       string
	WorkspaceID string
	WorkDir     string
	Client      string
	TokenBudget int
	ProcessID   string
	IncludeAll  bool // include proposed/to_verify entries if true
}

// RecallResult is the compact payload returned to AI Agents.
type RecallResult struct {
	Query             string        `json:"query"`
	Memories          []MemoryEntry `json:"memories"`
	Snippets          []SearchHit   `json:"snippets"`
	SkippedDuplicates int           `json:"skipped_duplicates,omitempty"`
	EstTokens         int           `json:"est_tokens"`
	TokenBudget       int           `json:"token_budget"`
}

// HandoffDraft is a compressed cross-Agent relay summary with explicit provenance anchors.
type HandoffDraft struct {
	SessionID    string        `json:"session_id"`
	SessionTitle string        `json:"session_title"`
	Client       string        `json:"client"`
	WorkspaceID  string        `json:"workspace_id"`
	WorkDir      string        `json:"work_dir"`
	Range        string        `json:"range"`
	TurnCount    int           `json:"turn_count"`
	Memories     []MemoryEntry `json:"memories,omitempty"`
	Markdown     string        `json:"markdown"`
	EstTokens    int           `json:"est_tokens"`
}

// SyncReport summarizes one incremental scan pass across all collectors.
type SyncReport struct {
	ScannedFiles   int            `json:"scanned_files"`
	UpdatedFiles   int            `json:"updated_files"`
	SkippedFiles   int            `json:"skipped_files"`
	FailedFiles    int            `json:"failed_files,omitempty"`
	Errors         []string       `json:"errors,omitempty"`
	NewTurns       int            `json:"new_turns"`
	ByClient       map[string]int `json:"by_client"`
	DurationMs     int64          `json:"duration_ms"`
	LastSyncedAt   string         `json:"last_synced_at"`
	CollectorCount int            `json:"collector_count"`
}

// Stats exposes lightweight counts for the UI and Overview card.
type Stats struct {
	TotalSessions  int            `json:"total_sessions"`
	TotalMessages  int            `json:"total_messages"`
	ConfirmedCount int            `json:"confirmed_count"`
	ProposedCount  int            `json:"proposed_count"`
	ByClient       map[string]int `json:"by_client"`
	Sources        []SourceStatus `json:"sources,omitempty"`
	LastSync       *SyncReport    `json:"last_sync,omitempty"`
}
