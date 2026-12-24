package policy

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Scopes defines fine-grained capabilities bound to an Agent bearer token.
type Scopes struct {
	RepoRead       bool     `json:"repo_read"`
	DBAliases      []string `json:"db_aliases"`    // ["*"] or explicit aliases
	DBReadOnly     bool     `json:"db_readonly"`   // always enforced true by default
	RedisAliases   []string `json:"redis_aliases"` // ["*"] or explicit aliases
	SearchAliases  []string `json:"search_aliases,omitempty"`
	SearchReadOnly bool     `json:"search_readonly,omitempty"`
	SSHAliases     []string `json:"ssh_aliases"` // ["*"] or explicit aliases
	SSHReadOnly    bool     `json:"ssh_readonly"`
	DockerRead     bool     `json:"docker_read"`
	EnvSchema      bool     `json:"env_schema"` // keys & status only, never secret values
}

func (s Scopes) AllowsDB(alias string) bool {
	return matchAlias(s.DBAliases, alias)
}

func (s Scopes) AllowsRedis(alias string) bool {
	return matchAlias(s.RedisAliases, alias)
}

func (s Scopes) AllowsSearch(alias string) bool {
	// Backward-compatible for existing wildcard read-only tokens created before SearchAliases was added
	if s.SearchAliases == nil && matchAlias(s.DBAliases, "*") {
		return true
	}
	return matchAlias(s.SearchAliases, alias)
}

func (s Scopes) AllowsSSH(alias string) bool {
	return matchAlias(s.SSHAliases, alias)
}

func matchAlias(list []string, target string) bool {
	for _, item := range list {
		if item == "*" || strings.EqualFold(item, target) {
			return true
		}
	}
	return false
}

var (
	sqlBlockComment   = regexp.MustCompile(`(?s)/\*.*?\*/`)
	sqlLineComment    = regexp.MustCompile(`(?m)(--|#).*$`)
	sqlDollarQuote    = regexp.MustCompile(`(?s)\$[a-zA-Z0-9_]*\$.*?\$[a-zA-Z0-9_]*\$`)
	sqlStringLit      = regexp.MustCompile(`'([^']|'')*'`)
	sqlForbidden      = regexp.MustCompile(`(?i)\b(insert|update|delete|drop|alter|create|truncate|grant|revoke|merge|replace|copy|call|exec|execute|vacuum|reindex|lock|set\s+transaction\s+read\s+write|into\s+outfile|into\s+dumpfile|load_file|pg_read_file|pg_read_binary_file|pg_ls_dir|lo_import|lo_export|dblink|pg_terminate_backend|pg_cancel_backend|pg_sleep|sleep|xp_cmdshell|sp_oacreate|openrowset|opendatasource|waitfor\s+delay|utl_file|utl_http|dbms_scheduler)\b`)
	sqlExplainAnalyze = regexp.MustCompile(`(?i)^\s*explain\b.*\banalyze\b`)
	sqlAllowedLead    = regexp.MustCompile(`(?i)^\s*(select|with|explain|show|describe|desc)\b`)
	sqlReadOnlyPragma = regexp.MustCompile(`(?i)^\s*pragma\s+(table_info|table_xinfo|index_list|index_info|foreign_key_list|database_list)\s*\([^;=]*\)\s*$`)
	sqlHasLimit       = regexp.MustCompile(`(?i)\blimit\s+\d+`)
	sqlCHTrailing     = regexp.MustCompile(`(?i)\b(format|settings)\b`)
	mssqlHasTopFetch  = regexp.MustCompile(`(?i)(^\s*select\s+(distinct\s+)?top\b|\bfetch\s+(next|first)\b)`)
	mssqlSelectLead   = regexp.MustCompile(`(?i)^(\s*select(?:\s+distinct)?)\b`)
	mongoShellFindRx  = regexp.MustCompile(`(?is)^(?:db\.)?([a-zA-Z0-9_.-]+)\.find\s*\((.*)\)\s*$`)
	schemaIdentRegex  = regexp.MustCompile(`^[a-zA-Z0-9_$-]{1,128}$`)
	searchIndexRegex  = regexp.MustCompile(`^[a-zA-Z0-9_.*,-]{1,256}$`)
)

// ValidateSchemaName verifies that a database schema/tenant name is a safe identifier
// and satisfies optional glob allowlist patterns (e.g. "tenant_*", "public").
func ValidateSchemaName(schema string, allowedPatterns []string) error {
	s := strings.TrimSpace(schema)
	if s == "" {
		return nil
	}
	if !schemaIdentRegex.MatchString(s) {
		return fmt.Errorf("invalid schema identifier %q", s)
	}
	if len(allowedPatterns) > 0 && !MatchSchemaPattern(s, allowedPatterns) {
		return fmt.Errorf("schema %q is not permitted by allowed_schemas policy %v", s, allowedPatterns)
	}
	return nil
}

// ValidateSearchIndex verifies that an Elasticsearch index or Solr core/collection name is safe.
func ValidateSearchIndex(index string, allowedPatterns []string) error {
	s := strings.TrimSpace(index)
	if s == "" {
		return nil
	}
	if strings.Contains(s, "..") || strings.ContainsAny(s, "/\\?# ") || !searchIndexRegex.MatchString(s) {
		return fmt.Errorf("invalid search index/core identifier %q", s)
	}
	if len(allowedPatterns) > 0 && !MatchSchemaPattern(s, allowedPatterns) {
		return fmt.Errorf("index/core %q is not permitted by allowed_indices policy %v", s, allowedPatterns)
	}
	return nil
}

// ValidateESQueryDSL ensures an Elasticsearch query body is strictly read-only and blocks script execution.
func ValidateESQueryDSL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	low := strings.ToLower(trimmed)
	for _, bad := range []string{`"script"`, `"script_fields"`, `"painless"`, `"runtime_mappings"`} {
		if strings.Contains(low, bad) {
			return fmt.Errorf("Elasticsearch DSL contains blocked scripting keyword %s", bad)
		}
	}
	return nil
}

// MatchSchemaPattern checks whether schema matches any exact or glob pattern (case-insensitive).
func MatchSchemaPattern(schema string, patterns []string) bool {
	if len(patterns) == 0 {
		return true
	}
	lowerTarget := strings.ToLower(strings.TrimSpace(schema))
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if p == "*" || p == lowerTarget {
			return true
		}
		if ok, err := path.Match(p, lowerTarget); err == nil && ok {
			return true
		}
	}
	return false
}

// FilterAllowedSchemas filters a list of discovered schemas against allowedPatterns.
func FilterAllowedSchemas(schemas []string, allowedPatterns []string) []string {
	if len(allowedPatterns) == 0 {
		return schemas
	}
	out := make([]string, 0, len(schemas))
	for _, s := range schemas {
		if MatchSchemaPattern(s, allowedPatterns) {
			out = append(out, s)
		}
	}
	return out
}

// ValidateReadOnlySQL validates that the query is a single read-only SQL statement
// and appends a safe LIMIT clause when appropriate (defaults to standard SQL dialect).
func ValidateReadOnlySQL(raw string, maxRows int) (string, error) {
	return ValidateReadOnlySQLForKind("postgres", raw, maxRows)
}

// ValidateReadOnlySQLForKind validates read-only queries with dialect-aware row limiting
// across PostgreSQL, MySQL, SQLite, ClickHouse, SQL Server (T-SQL TOP), Oracle, and MongoDB.
func ValidateReadOnlySQLForKind(kind, raw string, maxRows int) (string, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	if maxRows <= 0 {
		maxRows = 200
	}
	if k == "mongodb" {
		return ValidateReadOnlyMongoQuery(raw, maxRows)
	}

	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("SQL query is empty")
	}
	cleaned := strings.TrimSpace(strings.TrimSuffix(trimmed, ";"))
	scrubbed := sqlBlockComment.ReplaceAllString(cleaned, " ")
	scrubbed = sqlLineComment.ReplaceAllString(scrubbed, " ")
	scrubbed = sqlDollarQuote.ReplaceAllString(scrubbed, "''")
	scrubbed = sqlStringLit.ReplaceAllString(scrubbed, "''")

	if strings.Contains(scrubbed, ";") {
		return "", errors.New("multiple SQL statements are not allowed")
	}
	if sqlExplainAnalyze.MatchString(scrubbed) {
		return "", errors.New("EXPLAIN ANALYZE is blocked in read-only mode (use plain EXPLAIN instead)")
	}
	if !sqlAllowedLead.MatchString(scrubbed) && !sqlReadOnlyPragma.MatchString(scrubbed) {
		return "", errors.New("only read-only queries (SELECT / WITH / EXPLAIN / SHOW / DESCRIBE) are allowed")
	}
	if sqlForbidden.MatchString(scrubbed) {
		return "", errors.New("write, file-access, or administrative SQL keywords are blocked by read-only policy")
	}

	leadLower := strings.ToLower(strings.TrimSpace(scrubbed))
	if !strings.HasPrefix(leadLower, "select") && !strings.HasPrefix(leadLower, "with") {
		return cleaned, nil
	}

	switch k {
	case "mssql":
		if strings.HasPrefix(leadLower, "select") && !mssqlHasTopFetch.MatchString(scrubbed) {
			if loc := mssqlSelectLead.FindStringIndex(cleaned); loc != nil {
				return fmt.Sprintf("%s TOP (%d)%s", cleaned[:loc[1]], maxRows, cleaned[loc[1]:]), nil
			}
		}
		return cleaned, nil
	case "oracle":
		// Oracle 11g/12c+ rejects LIMIT and trailing semicolons; cursor read caps rows at maxRows.
		return cleaned, nil
	case "clickhouse":
		if !sqlHasLimit.MatchString(scrubbed) && !sqlCHTrailing.MatchString(scrubbed) {
			return fmt.Sprintf("%s LIMIT %d", cleaned, maxRows), nil
		}
		return cleaned, nil
	default:
		if !sqlHasLimit.MatchString(scrubbed) {
			return fmt.Sprintf("%s LIMIT %d", cleaned, maxRows), nil
		}
		return cleaned, nil
	}
}

// ValidateReadOnlyMongoQuery normalizes and validates a read-only MongoDB JSON query spec
// or shell shorthand `db.collection.find({...})`, blocking write/JS stages ($out, $merge, $where, $function).
func ValidateReadOnlyMongoQuery(raw string, maxRows int) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("MongoDB query is empty")
	}
	if maxRows <= 0 {
		maxRows = 200
	}

	// Normalize `db.users.find({...})` or `users.find()` shorthand into canonical JSON
	if !strings.HasPrefix(trimmed, "{") {
		m := mongoShellFindRx.FindStringSubmatch(trimmed)
		if m == nil {
			return "", errors.New(`MongoDB query must be JSON (e.g. {"collection":"users","filter":{},"limit":50}) or collection.find({...})`)
		}
		col := strings.TrimSpace(m[1])
		arg := strings.TrimSpace(m[2])
		filter := map[string]any{}
		if arg != "" {
			if err := json.Unmarshal([]byte(arg), &filter); err != nil {
				return "", fmt.Errorf("invalid JSON filter inside %s.find(...): %w", col, err)
			}
		}
		norm, _ := json.Marshal(map[string]any{
			"collection": col,
			"filter":     filter,
			"limit":      min(50, maxRows),
		})
		trimmed = string(norm)
	}

	low := strings.ToLower(trimmed)
	for _, blocked := range []string{`"$out"`, `"$merge"`, `"$where"`, `"$function"`, `"$accumulator"`} {
		if strings.Contains(low, blocked) {
			return "", fmt.Errorf("MongoDB query contains blocked write/script operator %s", blocked)
		}
	}

	var spec map[string]any
	if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
		return "", fmt.Errorf("invalid MongoDB query JSON: %w", err)
	}
	col, _ := spec["collection"].(string)
	if strings.TrimSpace(col) == "" {
		return "", errors.New(`MongoDB query requires a non-empty "collection" field`)
	}
	if op, ok := spec["op"].(string); ok {
		opLow := strings.ToLower(strings.TrimSpace(op))
		if opLow != "" && opLow != "find" && opLow != "aggregate" && opLow != "count" {
			return "", fmt.Errorf("only read-only MongoDB operations (find / aggregate / count) are allowed in query mode, got %q", op)
		}
	}
	if lim, ok := spec["limit"].(float64); !ok || int(lim) <= 0 || int(lim) > maxRows {
		spec["limit"] = maxRows
	}
	out, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

var (
	sqlWriteAllowedLead = regexp.MustCompile(`(?is)^\s*(insert|update|delete|replace|merge|with|create|alter)\b`)
	sqlCatastrophic     = regexp.MustCompile(`(?i)\b(drop\s+(database|schema|tablespace)|truncate\s+table|into\s+outfile|load_file|pg_read_file|copy\s+.*\s+(from|to)\s+program)\b`)
	sqlUpdateOrDelete   = regexp.MustCompile(`(?is)^\s*(update|delete)\b`)
	sqlHasWhere         = regexp.MustCompile(`(?i)\bwhere\b`)
)

// ValidateWriteSQL validates a single write SQL statement when a database has explicitly enabled write access.
// Allows INSERT / UPDATE / DELETE / REPLACE / MERGE / CREATE / ALTER while blocking multi-statement injection,
// catastrophic DROP DATABASE / TRUNCATE wipes, and accidental UPDATE/DELETE without a WHERE clause.
func ValidateWriteSQL(raw string) (string, error) {
	return validateWriteSQL(raw, false)
}

var mysqlBatchLead = regexp.MustCompile("(?i)^\\s*(insert|update|delete|replace)\\b")

// MySQL DDL can implicitly commit earlier statements even inside a transaction.
func ValidateMySQLBatchSQL(raw string) (string, error) {
	return validateWriteSQL(raw, true)
}

var sqlTxControlOnly = regexp.MustCompile(`(?i)^\s*(begin(\s+(transaction|work))?|start\s+transaction|commit(\s+(transaction|work))?|end(\s+(transaction|work))?)\s*$`)

// splitSQLStatements splits a SQL script on top-level semicolons while respecting
// single/double quotes, PostgreSQL dollar-quoted strings ($tag$...$tag$), -- line comments, and /* ... */ block comments.
func splitSQLStatements(script string) []string {
	var out []string
	var cur strings.Builder
	n := len(script)
	inSingle := false
	inDouble := false
	inLineComment := false
	inBlockComment := false
	dollarTag := ""

	for i := 0; i < n; i++ {
		ch := script[i]
		var next byte
		if i+1 < n {
			next = script[i+1]
		}

		if inLineComment {
			cur.WriteByte(ch)
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			cur.WriteByte(ch)
			if ch == '*' && next == '/' {
				cur.WriteByte(next)
				i++
				inBlockComment = false
			}
			continue
		}
		if dollarTag != "" {
			if ch == '$' && strings.HasPrefix(script[i:], dollarTag) {
				cur.WriteString(dollarTag)
				i += len(dollarTag) - 1
				dollarTag = ""
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if inSingle {
			cur.WriteByte(ch)
			if ch == '\'' {
				if next == '\'' {
					cur.WriteByte(next)
					i++
				} else {
					inSingle = false
				}
			}
			continue
		}
		if inDouble {
			cur.WriteByte(ch)
			if ch == '"' {
				if next == '"' {
					cur.WriteByte(next)
					i++
				} else {
					inDouble = false
				}
			}
			continue
		}

		if ch == '-' && next == '-' {
			cur.WriteByte(ch)
			cur.WriteByte(next)
			i++
			inLineComment = true
			continue
		}
		if ch == '/' && next == '*' {
			cur.WriteByte(ch)
			cur.WriteByte(next)
			i++
			inBlockComment = true
			continue
		}
		if ch == '\'' {
			inSingle = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' {
			inDouble = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '$' {
			// Match $tag$ where tag is empty or [A-Za-z0-9_]*
			j := i + 1
			for j < n && ((script[j] >= 'a' && script[j] <= 'z') || (script[j] >= 'A' && script[j] <= 'Z') || (script[j] >= '0' && script[j] <= '9') || script[j] == '_') {
				j++
			}
			if j < n && script[j] == '$' {
				dollarTag = script[i : j+1]
				cur.WriteString(dollarTag)
				i = j
				continue
			}
		}
		if ch == ';' {
			part := strings.TrimSpace(cur.String())
			if part != "" {
				out = append(out, part)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if tail := strings.TrimSpace(cur.String()); tail != "" {
		out = append(out, tail)
	}
	return out
}

// NormalizeWriteSQLBatch prepares SQL input for db_execute on transactional SQL dialects:
// safely splits multi-statement scripts and strips empty/comment-only chunks and redundant
// BEGIN/START TRANSACTION/COMMIT wrappers (since ExecuteWriteBatch already runs inside a transaction).
// Non-transactional dialects (MongoDB, ClickHouse) are returned untouched for strict single-op validation.
func NormalizeWriteSQLBatch(kind, rawSQL string, statements []string) []string {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "mongodb" || k == "clickhouse" {
		if len(statements) == 0 && strings.TrimSpace(rawSQL) != "" {
			return []string{rawSQL}
		}
		return statements
	}

	var candidates []string
	if len(statements) > 0 {
		candidates = statements
	} else if strings.TrimSpace(rawSQL) != "" {
		candidates = splitSQLStatements(rawSQL)
	}

	cleaned := make([]string, 0, len(candidates))
	for _, st := range candidates {
		trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(st), ";"))
		if trimmed == "" {
			continue
		}
		scrubbed := sqlBlockComment.ReplaceAllString(trimmed, " ")
		scrubbed = sqlLineComment.ReplaceAllString(scrubbed, " ")
		if strings.TrimSpace(scrubbed) == "" {
			continue
		}
		if sqlTxControlOnly.MatchString(scrubbed) {
			continue
		}
		cleaned = append(cleaned, trimmed)
	}
	return cleaned
}

// ValidateWriteQueryForKind validates write statements across SQL engines, ClickHouse, and MongoDB.
func ValidateWriteQueryForKind(kind, raw string, batchSize int) (string, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	switch k {
	case "mongodb":
		if batchSize > 1 {
			return "", errors.New("MongoDB standalone connections do not support multi-statement atomic rollback transactions; execute 1 write operation per call")
		}
		return ValidateWriteMongoOp(raw)
	case "clickhouse":
		if batchSize > 1 {
			return "", errors.New("ClickHouse does not support multi-statement atomic rollback transactions; execute 1 statement per call")
		}
		return validateWriteSQL(raw, false)
	case "mysql":
		if batchSize > 1 {
			return validateWriteSQL(raw, true)
		}
		return validateWriteSQL(raw, false)
	default:
		return validateWriteSQL(raw, false)
	}
}

// ValidateWriteMongoOp validates a MongoDB write specification when write access is enabled,
// blocking collection/database drops and blocking empty-filter update/delete wipes.
func ValidateWriteMongoOp(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("MongoDB write operation is empty")
	}
	var spec map[string]any
	if err := json.Unmarshal([]byte(trimmed), &spec); err != nil {
		return "", fmt.Errorf(`MongoDB write must be JSON (e.g. {"collection":"users","op":"insertOne","document":{...}}): %w`, err)
	}
	col, _ := spec["collection"].(string)
	if strings.TrimSpace(col) == "" {
		return "", errors.New(`MongoDB write requires a non-empty "collection" field`)
	}
	op, _ := spec["op"].(string)
	if strings.TrimSpace(op) == "" {
		if alt, _ := spec["action"].(string); strings.TrimSpace(alt) != "" {
			op = alt
			spec["op"] = op
		}
	}
	switch op {
	case "insertOne":
		if _, ok := spec["document"].(map[string]any); !ok {
			return "", errors.New(`MongoDB insertOne requires a JSON object "document"`)
		}
	case "insertMany":
		docs, ok := spec["documents"].([]any)
		if !ok || len(docs) == 0 {
			return "", errors.New(`MongoDB insertMany requires a non-empty "documents" array`)
		}
	case "updateOne", "updateMany":
		flt, ok := spec["filter"].(map[string]any)
		if !ok || len(flt) == 0 {
			return "", fmt.Errorf("MongoDB %s without a non-empty filter is blocked by safety guardrail to prevent full-collection modification", op)
		}
		if _, uok := spec["update"].(map[string]any); !uok {
			return "", fmt.Errorf(`MongoDB %s requires a JSON object "update" (e.g. {"$set": {...}})`, op)
		}
	case "deleteOne", "deleteMany":
		flt, ok := spec["filter"].(map[string]any)
		if !ok || len(flt) == 0 {
			return "", fmt.Errorf("MongoDB %s without a non-empty filter is blocked by safety guardrail to prevent full-collection wipe", op)
		}
	default:
		return "", fmt.Errorf("unsupported or blocked MongoDB write op %q (allowed: insertOne, insertMany, updateOne, updateMany, deleteOne, deleteMany)", op)
	}
	out, err := json.Marshal(spec)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func validateWriteSQL(raw string, mysqlBatch bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("SQL statement is empty")
	}
	cleaned := strings.TrimSuffix(trimmed, ";")
	scrubbed := sqlBlockComment.ReplaceAllString(cleaned, " ")
	scrubbed = sqlLineComment.ReplaceAllString(scrubbed, " ")
	scrubbed = sqlDollarQuote.ReplaceAllString(scrubbed, "''")
	scrubbed = sqlStringLit.ReplaceAllString(scrubbed, "''")

	if strings.Contains(scrubbed, ";") {
		return "", errors.New("multiple SQL statements in a single call are not allowed")
	}
	if mysqlBatch && (!mysqlBatchLead.MatchString(scrubbed) || strings.Contains(cleaned, "/*!") || strings.Contains(strings.ToUpper(cleaned), "/*M!")) {
		return "", errors.New("MySQL batches require INSERT / UPDATE / DELETE / REPLACE on transactional tables without executable comments")
	}
	if !sqlWriteAllowedLead.MatchString(scrubbed) {
		return "", errors.New("only INSERT / UPDATE / DELETE / REPLACE / MERGE / CREATE / ALTER statements are allowed in db_execute (use db_query for SELECT)")
	}
	if sqlCatastrophic.MatchString(scrubbed) {
		return "", errors.New("catastrophic SQL operation (DROP DATABASE/SCHEMA, TRUNCATE TABLE, file/program access) is blocked by safety guardrail")
	}
	if sqlUpdateOrDelete.MatchString(scrubbed) && !sqlHasWhere.MatchString(scrubbed) {
		return "", errors.New("UPDATE / DELETE without a WHERE clause is blocked by safety guardrail to prevent full-table wipe")
	}
	return cleaned, nil
}

var forbiddenRedisCommands = []string{
	"KEYS", "FLUSHDB", "FLUSHALL", "CONFIG", "DEBUG", "SHUTDOWN",
	"SAVE", "BGSAVE", "BGREWRITEAOF", "SLAVEOF", "REPLICAOF",
	"EVAL", "EVALSHA", "SCRIPT", "MODULE", "ACL", "MIGRATE",
	"RESTORE", "DEL", "UNLINK", "SET", "MSET", "HSET", "LPUSH", "RPUSH", "SADD", "ZADD",
}

func ValidateReadOnlyRedisCommand(cmd string) error {
	upper := strings.ToUpper(strings.TrimSpace(cmd))
	if upper == "" {
		return errors.New("redis command is empty")
	}
	if slices.Contains(forbiddenRedisCommands, upper) {
		return fmt.Errorf("redis command %q is blocked by read-only / safe-scan policy", upper)
	}
	return nil
}

var defaultDeniedSSHPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\brm\s+(-[a-zA-Z]*r[a-zA-Z]*f|-[a-zA-Z]*f[a-zA-Z]*r|--force|--recursive)`),
	regexp.MustCompile(`(?i)\bmkfs(\.[a-z0-9]+)?\b`),
	regexp.MustCompile(`(?i)\bdd\s+if=`),
	regexp.MustCompile(`(?i)\b(shutdown|reboot|poweroff|halt|init\s+0|init\s+6)\b`),
	regexp.MustCompile(`(?i)\bchmod\s+(-R\s+)?777\s+/`),
	regexp.MustCompile(`(?i)\bchown\s+-R\s+.*\s+/\s*$`),
	regexp.MustCompile(`:\(\)\s*\{\s*:\|:\s*&\s*\}\s*;\s*:`),
	regexp.MustCompile(`(?i)>\s*/dev/sd[a-z]`),
	regexp.MustCompile(`(?i)\b(iptables\s+-F|ufw\s+disable)\b`),
}

// Note: "env" / "printenv" are deliberately excluded so Agent read-only shells cannot dump host secrets.
var readOnlySSHAllowedBins = []string{
	"ls", "cat", "head", "tail", "grep", "egrep", "fgrep", "rg", "find", "stat", "wc",
	"ps", "top", "df", "du", "free", "uptime", "uname", "whoami", "id", "hostname",
	"ss", "netstat", "ip", "journalctl", "systemctl", "docker", "pwd", "date", "awk", "sed", "sort", "uniq", "cut", "tr",
}

// ValidateSSHCommand enforces default deny rules, custom patterns, and hardened read-only mode.
func ValidateSSHCommand(cmd string, readOnly bool, mode string, customPatterns []string) error {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return errors.New("SSH command is empty")
	}

	for _, rx := range defaultDeniedSSHPatterns {
		if rx.MatchString(trimmed) {
			return fmt.Errorf("SSH command blocked by built-in safety rule (%s)", rx.String())
		}
	}

	if mode == "allowlist" && len(customPatterns) > 0 {
		matched := false
		for _, p := range customPatterns {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if rx, err := regexp.Compile(p); err == nil && rx.MatchString(trimmed) {
				matched = true
				break
			}
		}
		if !matched {
			return errors.New("SSH command does not match host allowlist policy")
		}
	} else {
		for _, p := range customPatterns {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if rx, err := regexp.Compile(p); err == nil && rx.MatchString(trimmed) {
				return fmt.Errorf("SSH command blocked by host denylist pattern %q", p)
			}
		}
	}

	if readOnly {
		if strings.ContainsAny(trimmed, ">;`&\n\r") ||
			strings.Contains(trimmed, "$(") ||
			strings.Contains(trimmed, "${") ||
			strings.Contains(trimmed, "||") ||
			strings.Contains(trimmed, "<(") {
			return errors.New("redirection, newlines, chaining (;, &, &&, ||), or subshell expansion is blocked in read-only SSH mode")
		}
		segments := strings.Split(trimmed, "|")
		for _, seg := range segments {
			fields := strings.Fields(strings.TrimSpace(seg))
			if len(fields) == 0 {
				continue
			}
			bin := path.Base(fields[0])
			if !slices.Contains(readOnlySSHAllowedBins, bin) {
				return fmt.Errorf("command %q is not permitted in read-only SSH mode", bin)
			}
			argsLow := strings.ToLower(strings.Join(fields[1:], " "))
			switch bin {
			case "systemctl":
				if len(fields) > 1 && !slices.Contains([]string{"status", "is-active", "list-units"}, fields[1]) {
					return fmt.Errorf("systemctl %q is blocked in read-only SSH mode", fields[1])
				}
			case "docker":
				// docker inspect is intentionally blocked here because raw inspect exposes container Env secrets
				if len(fields) > 1 && !slices.Contains([]string{"ps", "logs", "stats", "images", "info", "version", "top", "port"}, fields[1]) {
					return fmt.Errorf("docker %q is blocked in read-only SSH mode", fields[1])
				}
			case "find":
				for _, bad := range []string{"-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint", "-fls"} {
					if strings.Contains(argsLow, bad) {
						return fmt.Errorf("find flag %q is blocked in read-only SSH mode", bad)
					}
				}
			case "sed":
				for _, f := range fields[1:] {
					if f == "-i" || strings.HasPrefix(f, "-i") || strings.HasPrefix(f, "--in-place") {
						return errors.New("sed in-place editing (-i) is blocked in read-only SSH mode")
					}
				}
				if strings.Contains(argsLow, "/e") || strings.Contains(argsLow, " w ") {
					return errors.New("sed write/exec commands are blocked in read-only SSH mode")
				}
			case "awk":
				if strings.Contains(argsLow, "system(") || strings.Contains(argsLow, "system ") || strings.Contains(argsLow, "getline") {
					return errors.New("awk system()/getline is blocked in read-only SSH mode")
				}
			case "cat", "head", "tail", "grep", "egrep", "fgrep", "rg":
				for _, f := range fields[1:] {
					if !strings.HasPrefix(f, "-") && IsSensitiveFilePath(f) {
						return fmt.Errorf("reading sensitive file %q is blocked by zero-plaintext policy", f)
					}
				}
			}
		}
	}
	return nil
}

var sensitiveFileExact = []string{
	".env", "id_rsa", "id_ed25519", "id_dsa", "id_ecdsa",
	"shadow", "gshadow", ".netrc", ".pgpass", ".my.cnf",
	"master.key", "vault.salt", "credentials", "kubeconfig",
}

var sensitiveFileExts = []string{".pem", ".key", ".p12", ".pfx", ".jks", ".keystore"}

// IsSensitiveFilePath reports whether a file path points to known credential/secret files.
func IsSensitiveFilePath(p string) bool {
	base := strings.ToLower(path.Base(strings.TrimSpace(p)))
	if base == "" || base == "." || base == "/" {
		return false
	}
	if slices.Contains(sensitiveFileExact, base) {
		return true
	}
	if strings.HasPrefix(base, ".env.") && !strings.HasSuffix(base, ".example") && !strings.HasSuffix(base, ".sample") && !strings.HasSuffix(base, ".template") {
		return true
	}
	for _, ext := range sensitiveFileExts {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	return false
}

// ValidateAllowedPath checks that remotePath stays within one of allowedRoots.
func ValidateAllowedPath(remotePath string, allowedRoots []string) (string, error) {
	if strings.TrimSpace(remotePath) == "" {
		return "", errors.New("remote path is empty")
	}
	clean := path.Clean("/" + strings.TrimPrefix(remotePath, "/"))
	if len(allowedRoots) == 0 {
		return clean, nil
	}
	for _, root := range allowedRoots {
		r := strings.TrimSpace(root)
		if r == "" {
			continue
		}
		cleanRoot := path.Clean("/" + strings.TrimPrefix(r, "/"))
		if clean == cleanRoot || cleanRoot == "/" || strings.HasPrefix(clean, cleanRoot+"/") {
			return clean, nil
		}
	}
	return "", fmt.Errorf("path %q is outside allowedRoots sandbox %v", clean, allowedRoots)
}

// ValidateSafeRemoteFile verifies both allowedRoots sandbox and sensitive credential file blocklist.
func ValidateSafeRemoteFile(remotePath string, allowedRoots []string) (string, error) {
	clean, err := ValidateAllowedPath(remotePath, allowedRoots)
	if err != nil {
		return "", err
	}
	if IsSensitiveFilePath(clean) {
		return "", fmt.Errorf("access to sensitive credential file %q is blocked by zero-plaintext policy", clean)
	}
	return clean, nil
}

// ValidateSafeLocalPath resolves a local file path for SFTP upload/download while blocking
// sensitive local credential directories (~/.ssh, ~/.devgent-box, ~/.aws, ~/.gnupg, ~/.kube)
// and credential filenames (.env, id_rsa, *.pem, master.key, etc.).
func ValidateSafeLocalPath(localPath string) (string, error) {
	raw := strings.TrimSpace(localPath)
	if raw == "" {
		return "", errors.New("local path is empty")
	}
	if strings.HasPrefix(raw, "~/") || raw == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if raw == "~" {
				raw = home
			} else {
				raw = filepath.Join(home, raw[2:])
			}
		}
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		return "", fmt.Errorf("invalid local path %q: %w", localPath, err)
	}
	checkPath := abs
	if real, rErr := filepath.EvalSymlinks(abs); rErr == nil && real != "" {
		checkPath = real
	} else if parentReal, pErr := filepath.EvalSymlinks(filepath.Dir(abs)); pErr == nil && parentReal != "" {
		checkPath = filepath.Join(parentReal, filepath.Base(abs))
	}

	slash := filepath.ToSlash(checkPath)
	if IsSensitiveFilePath(slash) {
		return "", fmt.Errorf("local sensitive credential file %q is blocked by zero-plaintext policy", localPath)
	}

	lowSlash := strings.ToLower(slash)
	blockedLocalSegments := []string{
		"/.ssh/", "/.devgent-box/", "/.loreline-hub/", "/.gnupg/", "/.aws/", "/.kube/",
	}
	for _, seg := range blockedLocalSegments {
		if strings.Contains(lowSlash, seg) || strings.HasSuffix(lowSlash, strings.TrimSuffix(seg, "/")) {
			return "", fmt.Errorf("local credential directory in %q is blocked by security policy", localPath)
		}
	}
	if lowSlash == "/etc/shadow" || lowSlash == "/etc/gshadow" || lowSlash == "/etc/sudoers" || strings.HasPrefix(lowSlash, "/etc/sudoers.d/") {
		return "", fmt.Errorf("system credential path %q is blocked by security policy", localPath)
	}
	return abs, nil
}

var defaultSensitiveColumnTokens = []string{
	"password", "passwd", "pwd_hash", "password_hash",
	"secret", "client_secret", "app_secret", "api_secret",
	"private_key", "access_key", "secret_key", "refresh_token", "access_token",
	"id_card", "ssn", "bank_card", "cvv",
}

// IsDefaultSensitiveColumn reports whether a database or search field name is high-sensitivity by default.
func IsDefaultSensitiveColumn(col string) bool {
	lc := strings.ToLower(strings.TrimSpace(col))
	if lc == "" {
		return false
	}
	for _, tok := range defaultSensitiveColumnTokens {
		if lc == tok || strings.HasSuffix(lc, "_"+tok) || strings.HasPrefix(lc, tok+"_") {
			return true
		}
	}
	return false
}

type secretRedactionRule struct {
	rx   *regexp.Regexp
	repl string
}

var outboundSecretRules = []secretRedactionRule{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`), "[REDACTED_PRIVATE_KEY]"},
	{regexp.MustCompile(`\bsk-(?:proj-|live-|test-)?[A-Za-z0-9_-]{20,}\b`), "[REDACTED_API_KEY]"},
	{regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`), "[REDACTED_AWS_KEY]"},
	{regexp.MustCompile(`\bgh[pousr]_[A-Za-z0-9]{24,}\b`), "[REDACTED_GH_TOKEN]"},
	{regexp.MustCompile(`\blh_live_[A-Za-z0-9_-]{12,}\b`), "[REDACTED_HUB_TOKEN]"},
	{regexp.MustCompile(`(?i)\b(bearer\s+)[A-Za-z0-9._-]{20,}\b`), "${1}[REDACTED_TOKEN]"},
	{regexp.MustCompile(`(?i)((?:postgres|postgresql|mysql|redis|mongodb|mongodb\+srv|clickhouse|sqlserver|mssql|oracle|amqp|http|https)://[^:\s/@]+:)([^@\s/]+)(@)`), "${1}[REDACTED]${3}"},
	{regexp.MustCompile(`(?i)((?:password|passwd|secret|api_key|apikey|access_token|private_key)\s*[:=]\s*["']?)([^\s"',;}{]{6,})`), "${1}[REDACTED]"},
}

// RedactSecrets scans outbound text (SSH output, Docker logs, SFTP previews, runner logs)
// and masks accidentally printed keys, private keys, Bearer tokens, and DSN passwords.
func RedactSecrets(input string) (string, int) {
	if input == "" {
		return "", 0
	}
	out := input
	hits := 0
	for _, rule := range outboundSecretRules {
		if rule.rx.MatchString(out) {
			matches := rule.rx.FindAllStringIndex(out, -1)
			hits += len(matches)
			out = rule.rx.ReplaceAllString(out, rule.repl)
		}
	}
	return out, hits
}
