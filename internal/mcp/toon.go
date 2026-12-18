package mcp

import (
	"bytes"
	"encoding/json"
	"sort"
	"strconv"
	"strings"
)

const staticSpaces = "                                " // 32 spaces (up to depth 16 zero-alloc)
const hexDigits = "0123456789abcdef"

func indentStr(depth int) string {
	n := depth * 2
	if n <= 0 {
		return ""
	}
	if n <= len(staticSpaces) {
		return staticSpaces[:n]
	}
	return strings.Repeat("  ", depth)
}

// isNumericLikeASCII matches ^[+-]?(?:[0-9]+(?:\.[0-9]+)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$ with zero regex overhead.
func isNumericLikeASCII(s string) bool {
	n := len(s)
	if n == 0 {
		return false
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
		if i == n {
			return false
		}
	}
	digitsBefore := 0
	for i < n && s[i] >= '0' && s[i] <= '9' {
		digitsBefore++
		i++
	}
	digitsAfter := 0
	if i < n && s[i] == '.' {
		i++
		for i < n && s[i] >= '0' && s[i] <= '9' {
			digitsAfter++
			i++
		}
		if digitsBefore > 0 && digitsAfter == 0 {
			return false
		}
	}
	if digitsBefore == 0 && digitsAfter == 0 {
		return false
	}
	if i < n && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < n && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expDigits := 0
		for i < n && s[i] >= '0' && s[i] <= '9' {
			expDigits++
			i++
		}
		if expDigits == 0 {
			return false
		}
	}
	return i == n
}

// isSafeTOONKey matches ^[A-Za-z_][A-Za-z0-9_.]*$ with zero regex overhead.
func isSafeTOONKey(k string) bool {
	n := len(k)
	if n == 0 {
		return false
	}
	c0 := k[0]
	if !((c0 >= 'A' && c0 <= 'Z') || (c0 >= 'a' && c0 <= 'z') || c0 == '_') {
		return false
	}
	for i := 1; i < n; i++ {
		c := k[i]
		if !((c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

func skipTOONForTool(toolName string) bool {
	switch toolName {
	case "project_plan", "project_handoff", "project_save_analysis",
		"hub_search_tools", "ext_search_tools",
		"db_switch", "db_execute", "ssh_write_file", "ssh_upload", "ssh_download":
		return true
	default:
		return false
	}
}

func isScalarValue(v any) bool {
	if v == nil {
		return true
	}
	switch v.(type) {
	case string, bool, float64, json.Number, int, int64:
		return true
	default:
		return false
	}
}

// writeQuotedTOONString streams official TOON SPEC.md §7 escaped string directly into sb (zero intermediate alloc).
func writeQuotedTOONString(sb *strings.Builder, s string) {
	sb.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b >= 0x20 && b != '\\' && b != '"' {
			continue
		}
		if i > start {
			sb.WriteString(s[start:i])
		}
		switch b {
		case '\\':
			sb.WriteString(`\\`)
		case '"':
			sb.WriteString(`\"`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\t':
			sb.WriteString(`\t`)
		default:
			var esc [6]byte
			esc[0] = '\\'
			esc[1] = 'u'
			esc[2] = '0'
			esc[3] = '0'
			esc[4] = hexDigits[b>>4]
			esc[5] = hexDigits[b&0x0f]
			sb.Write(esc[:])
		}
		start = i + 1
	}
	if start < len(s) {
		sb.WriteString(s[start:])
	}
	sb.WriteByte('"')
}

// needsTOONQuotes implements official TOON SPEC.md §7 string quoting rules.
func needsTOONQuotes(s string) bool {
	n := len(s)
	if n == 0 {
		return true
	}
	if n <= 8 && (s == "true" || s == "false" || s == "null" || s == "NaN" || s == "Infinity") {
		return true
	}
	b0, bLast := s[0], s[n-1]
	if b0 == ' ' || b0 == '\t' || bLast == ' ' || bLast == '\t' {
		return true
	}
	if (b0 >= 0x80 || bLast >= 0x80) && strings.TrimSpace(s) != s {
		return true
	}
	if b0 == '-' || b0 == '#' || (n >= 3 && b0 == 0xEF && s[1] == 0xBB && s[2] == 0xBF) {
		return true
	}
	if ((b0 >= '0' && b0 <= '9') || b0 == '+' || b0 == '.') && isNumericLikeASCII(s) {
		return true
	}
	for i := 0; i < n; i++ {
		b := s[i]
		if b < 0x20 || b == ':' || b == '"' || b == '\\' || b == ',' || b == '[' || b == ']' || b == '{' || b == '}' {
			return true
		}
	}
	return false
}

func writeTOONKey(sb *strings.Builder, k string) {
	if isSafeTOONKey(k) {
		sb.WriteString(k)
	} else {
		writeQuotedTOONString(sb, k)
	}
}

func writeTOONPrimitive(sb *strings.Builder, v any) {
	if v == nil {
		sb.WriteString("null")
		return
	}
	switch tv := v.(type) {
	case string:
		if needsTOONQuotes(tv) {
			writeQuotedTOONString(sb, tv)
		} else {
			sb.WriteString(tv)
		}
	case bool:
		if tv {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case json.Number:
		sb.WriteString(tv.String())
	case float64:
		var buf [32]byte
		sb.Write(strconv.AppendFloat(buf[:0], tv, 'f', -1, 64))
	case int:
		sb.WriteString(strconv.Itoa(tv))
	case int64:
		var buf [24]byte
		sb.Write(strconv.AppendInt(buf[:0], tv, 10))
	default:
		b, err := json.Marshal(tv)
		if err != nil {
			writeQuotedTOONString(sb, "")
			return
		}
		writeQuotedTOONString(sb, string(b))
	}
}

func writePrimitiveSliceInline(sb *strings.Builder, arr []any) {
	for i, item := range arr {
		if i > 0 {
			sb.WriteByte(',')
		}
		writeTOONPrimitive(sb, item)
	}
}

func writeFieldHeaderBraces(sb *strings.Builder, fields []string) {
	sb.WriteByte('{')
	for i, f := range fields {
		if i > 0 {
			sb.WriteByte(',')
		}
		writeTOONKey(sb, f)
	}
	sb.WriteString("}:\n")
}

func writeBracketLen(sb *strings.Builder, n int) {
	sb.WriteByte('[')
	sb.WriteString(strconv.Itoa(n))
	sb.WriteByte(']')
}

var toonKeyPriority = map[string]int{
	"id": 1, "name": 2, "alias": 3, "slug": 4, "path": 5, "table": 6,
	"column": 7, "symbol": 8, "kind": 9, "type": 10, "status": 11, "host": 12, "port": 13, "pid": 14,
}

func detectUniformObjectSlice(arr []any) (fields []string, rows []map[string]any, ok bool) {
	if len(arr) == 0 {
		return nil, nil, false
	}
	var firstMap map[string]any
	for idx, item := range arr {
		m, isMap := item.(map[string]any)
		if !isMap || len(m) == 0 {
			return nil, nil, false
		}
		if idx == 0 {
			firstMap = m
			for _, val := range m {
				if !isScalarValue(val) {
					return nil, nil, false
				}
			}
		} else {
			if len(m) != len(firstMap) {
				return nil, nil, false
			}
			for k, val := range m {
				if _, exists := firstMap[k]; !exists || !isScalarValue(val) {
					return nil, nil, false
				}
			}
		}
	}
	keyOrder := make([]string, 0, len(firstMap))
	for k := range firstMap {
		keyOrder = append(keyOrder, k)
	}
	rows = make([]map[string]any, len(arr))
	for i, item := range arr {
		rows[i] = item.(map[string]any)
	}
	sort.Slice(keyOrder, func(i, j int) bool {
		pi, pj := toonKeyPriority[keyOrder[i]], toonKeyPriority[keyOrder[j]]
		if pi > 0 && pj > 0 {
			return pi < pj
		}
		if pi > 0 {
			return true
		}
		if pj > 0 {
			return false
		}
		return keyOrder[i] < keyOrder[j]
	})
	return keyOrder, rows, true
}

func writeIndentedUniformTable(sb *strings.Builder, indent, label string, fields []string, rows []map[string]any) {
	sb.WriteString(indent)
	if label != "" {
		writeTOONKey(sb, label)
	}
	writeBracketLen(sb, len(rows))
	writeFieldHeaderBraces(sb, fields)
	for _, r := range rows {
		sb.WriteString(indent)
		sb.WriteString("  ")
		for i, f := range fields {
			if i > 0 {
				sb.WriteByte(',')
			}
			writeTOONPrimitive(sb, r[f])
		}
		sb.WriteByte('\n')
	}
}

func detectColumnarBlock(m map[string]any) (cols []string, rows [][]any, ok bool) {
	rawCols, hasCols := m["columns"].([]any)
	rawRows, hasRows := m["rows"].([]any)
	if !hasCols || !hasRows || len(rawCols) == 0 || len(rawRows) == 0 {
		return nil, nil, false
	}
	cols = make([]string, len(rawCols))
	for i, c := range rawCols {
		cs, isStr := c.(string)
		if !isStr {
			return nil, nil, false
		}
		cols[i] = cs
	}
	rows = make([][]any, len(rawRows))
	for i, rr := range rawRows {
		ra, isArr := rr.([]any)
		if !isArr {
			return nil, nil, false
		}
		for _, cell := range ra {
			if !isScalarValue(cell) {
				return nil, nil, false
			}
		}
		rows[i] = ra
	}
	return cols, rows, true
}

func isPrimitiveSlice(arr []any) bool {
	for _, item := range arr {
		if !isScalarValue(item) {
			return false
		}
	}
	return true
}

func fieldOrderBucket(v any) int {
	if isScalarValue(v) {
		return 0
	}
	if arr, ok := v.([]any); ok {
		if len(arr) == 0 || isPrimitiveSlice(arr) {
			return 1
		}
		return 3
	}
	if _, ok := v.(map[string]any); ok {
		return 2
	}
	return 4
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		bi, bj := fieldOrderBucket(m[keys[i]]), fieldOrderBucket(m[keys[j]])
		if bi != bj {
			return bi < bj
		}
		return keys[i] < keys[j]
	})
	return keys
}

func writeTOONMap(sb *strings.Builder, depth int, m map[string]any) {
	indent := indentStr(depth)
	cols, colRows, hasColumnar := detectColumnarBlock(m)
	keys := sortedMapKeys(m)

	for _, k := range keys {
		if hasColumnar && (k == "columns" || k == "rows") {
			continue
		}
		writeTOONField(sb, depth, k, m[k])
	}
	if hasColumnar {
		sb.WriteString(indent)
		sb.WriteString("rows")
		writeBracketLen(sb, len(colRows))
		writeFieldHeaderBraces(sb, cols)
		for _, r := range colRows {
			sb.WriteString(indent)
			sb.WriteString("  ")
			for i := 0; i < len(cols); i++ {
				if i > 0 {
					sb.WriteByte(',')
				}
				var cell any
				if i < len(r) {
					cell = r[i]
				}
				writeTOONPrimitive(sb, cell)
			}
			sb.WriteByte('\n')
		}
	}
}

func writeTOONListElement(sb *strings.Builder, depth int, elem any) {
	indent := indentStr(depth)
	if isScalarValue(elem) {
		sb.WriteString(indent)
		sb.WriteString("- ")
		writeTOONPrimitive(sb, elem)
		sb.WriteByte('\n')
		return
	}
	switch tv := elem.(type) {
	case []any:
		sb.WriteString(indent)
		if len(tv) == 0 {
			sb.WriteString("- []\n")
			return
		}
		if isPrimitiveSlice(tv) {
			sb.WriteString("- ")
			writeBracketLen(sb, len(tv))
			sb.WriteString(": ")
			writePrimitiveSliceInline(sb, tv)
			sb.WriteByte('\n')
			return
		}
		if fields, rows, ok := detectUniformObjectSlice(tv); ok {
			sb.WriteString("- ")
			writeBracketLen(sb, len(rows))
			writeFieldHeaderBraces(sb, fields)
			rowIndent := indentStr(depth + 1)
			for _, r := range rows {
				sb.WriteString(rowIndent)
				for i, f := range fields {
					if i > 0 {
						sb.WriteByte(',')
					}
					writeTOONPrimitive(sb, r[f])
				}
				sb.WriteByte('\n')
			}
			return
		}
		sb.WriteString("- ")
		writeBracketLen(sb, len(tv))
		sb.WriteString(":\n")
		for _, sub := range tv {
			writeTOONListElement(sb, depth+1, sub)
		}

	case map[string]any:
		if len(tv) == 0 {
			sb.WriteString(indent)
			sb.WriteString("-\n")
			return
		}
		ikeys := sortedMapKeys(tv)
		firstK := ikeys[0]
		firstV := tv[firstK]

		sb.WriteString(indent)
		sb.WriteString("- ")
		writeTOONKey(sb, firstK)

		switch fv := firstV.(type) {
		case map[string]any:
			sb.WriteString(":\n")
			if len(fv) > 0 {
				writeTOONMap(sb, depth+2, fv)
			}
		case []any:
			if len(fv) == 0 {
				sb.WriteString(": []\n")
			} else if isPrimitiveSlice(fv) {
				writeBracketLen(sb, len(fv))
				sb.WriteString(": ")
				writePrimitiveSliceInline(sb, fv)
				sb.WriteByte('\n')
			} else if fields, rows, ok := detectUniformObjectSlice(fv); ok {
				writeBracketLen(sb, len(rows))
				writeFieldHeaderBraces(sb, fields)
				rowIndent := indentStr(depth + 2)
				for _, r := range rows {
					sb.WriteString(rowIndent)
					for i, f := range fields {
						if i > 0 {
							sb.WriteByte(',')
						}
						writeTOONPrimitive(sb, r[f])
					}
					sb.WriteByte('\n')
				}
			} else {
				writeBracketLen(sb, len(fv))
				sb.WriteString(":\n")
				for _, sub := range fv {
					writeTOONListElement(sb, depth+2, sub)
				}
			}
		default:
			sb.WriteString(": ")
			writeTOONPrimitive(sb, firstV)
			sb.WriteByte('\n')
		}

		for _, rk := range ikeys[1:] {
			writeTOONField(sb, depth+1, rk, tv[rk])
		}
	}
}

func writeTOONField(sb *strings.Builder, depth int, key string, val any) {
	indent := indentStr(depth)
	sb.WriteString(indent)
	writeTOONKey(sb, key)

	if isScalarValue(val) {
		sb.WriteString(": ")
		writeTOONPrimitive(sb, val)
		sb.WriteByte('\n')
		return
	}

	switch tv := val.(type) {
	case map[string]any:
		sb.WriteString(":\n")
		if len(tv) > 0 {
			writeTOONMap(sb, depth+1, tv)
		}

	case []any:
		if len(tv) == 0 {
			sb.WriteString(": []\n")
			return
		}
		if isPrimitiveSlice(tv) {
			writeBracketLen(sb, len(tv))
			sb.WriteString(": ")
			writePrimitiveSliceInline(sb, tv)
			sb.WriteByte('\n')
			return
		}
		if fields, rows, ok := detectUniformObjectSlice(tv); ok {
			// Reset current line prefix and let writeIndentedUniformTable write header
			writeBracketLen(sb, len(rows))
			writeFieldHeaderBraces(sb, fields)
			for _, r := range rows {
				sb.WriteString(indent)
				sb.WriteString("  ")
				for i, f := range fields {
					if i > 0 {
						sb.WriteByte(',')
					}
					writeTOONPrimitive(sb, r[f])
				}
				sb.WriteByte('\n')
			}
			return
		}
		writeBracketLen(sb, len(tv))
		sb.WriteString(":\n")
		for _, elem := range tv {
			writeTOONListElement(sb, depth+1, elem)
		}

	default:
		b, _ := json.Marshal(tv)
		sb.WriteString(": ")
		writeQuotedTOONString(sb, string(b))
		sb.WriteByte('\n')
	}
}

// EncodeTOONPayload encodes structured JSON payloads into strict official TOON v4 (toon-format/spec)
// with zero regex overhead, zero-copy input reader, and pre-allocated streaming buffer.
func EncodeTOONPayload(toolName string, args map[string]any, compactJSON []byte) (toonText string, rev string, usedTOON bool, savedBytes int) {
	rev = ShortRevHash(compactJSON)
	if len(compactJSON) < 96 || skipTOONForTool(toolName) {
		return string(compactJSON), rev, false, 0
	}
	if strings.EqualFold(strings.TrimSpace(argStr(args, "format")), "json") {
		return string(compactJSON), rev, false, 0
	}

	var parsed any
	dec := json.NewDecoder(bytes.NewReader(compactJSON))
	dec.UseNumber()
	if err := dec.Decode(&parsed); err != nil {
		return string(compactJSON), rev, false, 0
	}

	var sb strings.Builder
	sb.Grow((len(compactJSON)*3)/4 + 64)
	sb.WriteString("# toon · rev: ")
	sb.WriteString(rev)
	sb.WriteByte('\n')

	switch root := parsed.(type) {
	case []any:
		if len(root) == 0 {
			return string(compactJSON), rev, false, 0
		}
		if isPrimitiveSlice(root) {
			writeBracketLen(&sb, len(root))
			sb.WriteString(": ")
			writePrimitiveSliceInline(&sb, root)
			sb.WriteByte('\n')
		} else if fields, rows, ok := detectUniformObjectSlice(root); ok {
			writeIndentedUniformTable(&sb, "", "", fields, rows)
		} else {
			writeBracketLen(&sb, len(root))
			sb.WriteString(":\n")
			for _, elem := range root {
				writeTOONListElement(&sb, 1, elem)
			}
		}
	case map[string]any:
		if len(root) == 0 {
			return string(compactJSON), rev, false, 0
		}
		writeTOONMap(&sb, 0, root)
	default:
		return string(compactJSON), rev, false, 0
	}

	out := strings.TrimRight(sb.String(), "\n")
	if len(out)+12 >= len(compactJSON) {
		return string(compactJSON), rev, false, 0
	}
	return out, rev, true, len(compactJSON) - len(out)
}
