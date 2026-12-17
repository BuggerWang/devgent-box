package codegraph

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	gts "github.com/odvcencio/gotreesitter"
	"github.com/odvcencio/gotreesitter/grammars"
)

func (e *Engine) getTagger(entry *grammars.LangEntry, lang *gts.Language) *gts.Tagger {
	if entry == nil || entry.TagsQuery == "" || lang == nil {
		return nil
	}
	e.taggerMu.Lock()
	defer e.taggerMu.Unlock()
	if tg, ok := e.taggers[entry.Name]; ok {
		return tg
	}
	tg, err := gts.NewTagger(lang, entry.TagsQuery)
	if err != nil {
		e.taggers[entry.Name] = nil
		return nil
	}
	e.taggers[entry.Name] = tg
	return tg
}

var vueScriptRx = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)

func (e *Engine) parseSource(rel string, raw []byte, sizeBytes, mtimeNS int64) parsedFileData {
	content := string(raw)
	lines := strings.Count(content, "\n") + 1
	pf := parsedFileData{
		Path:      rel,
		Module:    moduleForRelPath(rel),
		Language:  detectFriendlyLang(rel),
		SizeBytes: sizeBytes,
		MTimeNS:   mtimeNS,
		Lines:     lines,
		Symbols:   []SymbolInfo{},
		Imports:   []string{},
		Calls:     []string{},
		Content:   content,
	}

	// Special handling for Vue SFC: parse <script> block with TypeScript/JavaScript Tree-sitter grammar
	parseBytes := raw
	parseFileName := rel
	lineOffset := 0
	if strings.HasSuffix(strings.ToLower(rel), ".vue") {
		if m := vueScriptRx.FindSubmatchIndex(raw); m != nil && len(m) >= 6 {
			attr := strings.ToLower(string(raw[m[2]:m[3]]))
			lineOffset = bytesCountNewlines(raw[:m[4]])
			parseBytes = raw[m[4]:m[5]]
			if strings.Contains(attr, "ts") {
				parseFileName = "script.ts"
			} else {
				parseFileName = "script.js"
			}
		}
	}

	entry := grammars.DetectLanguage(parseFileName)
	if entry != nil && entry.Language != nil && isCodeGrammar(entry.Name) {
		if pf.Language == "text" {
			pf.Language = entry.Name
		}
		func() {
			defer func() { _ = recover() }()
			tree, err := entry.Parse(parseBytes)
			if err != nil || tree == nil {
				return
			}
			defer tree.Release()

			lang := entry.Language()
			seenSym := map[string]bool{}
			seenCall := map[string]bool{}

			// 1. Official Tree-sitter TagsQuery extraction (multi-language definitions & calls)
			if tg := e.getTagger(entry, lang); tg != nil {
				tags := tg.TagTree(tree)
				for _, t := range tags {
					name := strings.TrimSpace(t.Name)
					if name == "" || len(name) > 96 {
						continue
					}
					if strings.HasPrefix(t.Kind, "definition.") {
						kind := strings.TrimPrefix(t.Kind, "definition.")
						line := int(t.NameRange.StartPoint.Row) + 1 + lineOffset
						endLine := int(t.Range.EndPoint.Row) + 1 + lineOffset
						key := fmt.Sprintf("%s:%s:%d", kind, name, line)
						if !seenSym[key] {
							seenSym[key] = true
							sig := extractLineSignature(parseBytes, t.Range.StartByte, t.Range.EndByte)
							pf.Symbols = append(pf.Symbols, SymbolInfo{
								Name:      name,
								Kind:      kind,
								Line:      line,
								EndLine:   endLine,
								Signature: sig,
							})
						}
					} else if strings.HasPrefix(t.Kind, "reference.") {
						if len(name) >= 3 && !seenCall[name] && len(pf.Calls) < 120 {
							seenCall[name] = true
							pf.Calls = append(pf.Calls, name)
						}
					}
				}
			}

			// 2. AST Walk for imports + fallback symbol definitions (for languages without full TagsQuery)
			root := tree.RootNode()
			if root != nil {
				seenImp := map[string]bool{}
				addImp := func(imp string) {
					imp = strings.Trim(strings.TrimSpace(imp), `"'`+"`<>")
					if imp != "" && len(imp) < 200 && !seenImp[imp] {
						seenImp[imp] = true
						pf.Imports = append(pf.Imports, imp)
					}
				}
				gts.Walk(root, func(n *gts.Node, depth int) gts.WalkAction {
					if depth > 8 {
						return gts.WalkSkipChildren
					}
					nt := n.Type(lang)
					switch nt {
					case "import_spec", "import_statement", "import_from_statement", "import_declaration",
						"export_statement", "use_declaration", "preproc_include", "namespace_use_declaration":
						// Try structured ImportItems first, then scan string/path child tokens
						for _, imp := range extractImportsFromNode(n, lang, parseBytes) {
							addImp(imp)
						}
						return gts.WalkSkipChildren
					case "function_declaration", "method_declaration", "class_declaration",
						"interface_declaration", "type_declaration", "struct_item", "trait_item",
						"function_definition", "class_definition", "function_item", "enum_declaration",
						"type_alias_declaration", "create_table_statement":
						if len(pf.Symbols) < 120 {
							if nameNode := n.ChildByFieldName("name", lang); nameNode != nil {
								name := strings.TrimSpace(nameNode.Text(parseBytes))
								if name != "" && len(name) <= 96 {
									line := int(nameNode.StartPoint().Row) + 1 + lineOffset
									endLine := int(n.EndPoint().Row) + 1 + lineOffset
									kind := simplifyNodeKind(nt)
									key := fmt.Sprintf("%s:%s:%d", kind, name, line)
									if !seenSym[key] {
										seenSym[key] = true
										pf.Symbols = append(pf.Symbols, SymbolInfo{
											Name:      name,
											Kind:      kind,
											Line:      line,
											EndLine:   endLine,
											Signature: extractLineSignature(parseBytes, n.StartByte(), n.EndByte()),
										})
									}
								}
							}
						}
					}
					return gts.WalkContinue
				})
			}
		}()
	}

	// Cap symbols per file for clean UI & compact MCP payloads
	if len(pf.Symbols) > 120 {
		pf.Symbols = pf.Symbols[:120]
	}
	assignSymbolIDs(pf.Language, rel, pf.Symbols)
	return pf
}

var (
	quotedStrRx    = regexp.MustCompile(`["'` + "`" + `]([^"'` + "`" + `\n]+)["'` + "`" + `]`)
	pyFromImportRx = regexp.MustCompile(`(?m)^\s*from\s+([a-zA-Z0-9_.]+)\s+import`)
	pyImportRx     = regexp.MustCompile(`(?m)^\s*import\s+([a-zA-Z0-9_.,\s]+)`)
	javaImportRx   = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([a-zA-Z0-9_.*]+)\s*;`)
	rustUseRx      = regexp.MustCompile(`(?m)^\s*use\s+([a-zA-Z0-9_:]+)`)
	cIncludeRx     = regexp.MustCompile(`#\s*include\s*["<]([^">]+)[">]`)
)

func extractImportsFromNode(n *gts.Node, lang *gts.Language, src []byte) []string {
	txt := n.Text(src)
	var out []string
	// 1. Quoted module paths (Go, JS/TS, C/C++ #include "...")
	for _, m := range quotedStrRx.FindAllStringSubmatch(txt, -1) {
		if len(m) > 1 {
			out = append(out, m[1])
		}
	}
	if len(out) > 0 {
		return out
	}
	// 2. Python from X import Y / import X
	if m := pyFromImportRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
		return out
	}
	if m := pyImportRx.FindStringSubmatch(txt); len(m) > 1 {
		for _, part := range strings.Split(m[1], ",") {
			seg := strings.Fields(strings.TrimSpace(part))
			if len(seg) > 0 {
				out = append(out, seg[0])
			}
		}
		return out
	}
	// 3. Java import com.foo.Bar;
	if m := javaImportRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
		return out
	}
	// 4. Rust use crate::foo::bar;
	if m := rustUseRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
		return out
	}
	// 5. C/C++ #include <foo.h>
	if m := cIncludeRx.FindStringSubmatch(txt); len(m) > 1 {
		out = append(out, m[1])
	}
	return out
}

func simplifyNodeKind(nt string) string {
	switch {
	case strings.Contains(nt, "method"):
		return "method"
	case strings.Contains(nt, "function"):
		return "function"
	case strings.Contains(nt, "class"):
		return "class"
	case strings.Contains(nt, "interface"), strings.Contains(nt, "trait"):
		return "interface"
	case strings.Contains(nt, "struct"):
		return "struct"
	case strings.Contains(nt, "table"):
		return "table"
	default:
		return "type"
	}
}

func extractLineSignature(src []byte, startByte, endByte uint32) string {
	if int(startByte) >= len(src) {
		return ""
	}
	end := int(endByte)
	if end > len(src) || end <= int(startByte) {
		end = len(src)
	}
	if end-int(startByte) > 180 {
		end = int(startByte) + 180
	}
	seg := string(src[startByte:end])
	if nl := strings.IndexByte(seg, '\n'); nl >= 0 {
		seg = seg[:nl]
	}
	seg = strings.TrimSpace(seg)
	seg = strings.TrimSuffix(seg, "{")
	seg = strings.TrimSpace(seg)
	if len(seg) > 140 {
		seg = seg[:140] + "…"
	}
	return seg
}

func bytesCountNewlines(b []byte) int {
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	return n
}

func isBinary(b []byte) bool {
	limit := len(b)
	if limit > 1024 {
		limit = 1024
	}
	for i := 0; i < limit; i++ {
		if b[i] == 0 {
			return true
		}
	}
	return false
}

func isCodeGrammar(lang string) bool {
	switch lang {
	case "go", "typescript", "tsx", "javascript", "python", "java", "kotlin",
		"rust", "c", "cpp", "c_sharp", "php", "ruby", "swift", "dart",
		"scala", "sql", "lua", "bash", "zig", "elixir", "haskell":
		return true
	}
	return false
}

func isIndexableFile(name string) bool {
	low := strings.ToLower(name)
	if strings.HasSuffix(low, ".min.js") || strings.HasSuffix(low, ".min.css") ||
		strings.HasSuffix(low, ".lock") || low == "go.sum" || low == "package-lock.json" || low == "pnpm-lock.yaml" {
		return false
	}
	switch filepath.Ext(low) {
	case ".go", ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte",
		".py", ".java", ".kt", ".kts", ".rs", ".c", ".h", ".cc", ".cpp", ".hpp",
		".cs", ".php", ".rb", ".swift", ".dart", ".scala", ".sql", ".sh", ".bash",
		".lua", ".zig", ".yaml", ".yml", ".toml", ".md", ".proto", ".graphql":
		return true
	}
	return low == "dockerfile" || low == "makefile"
}

func detectFriendlyLang(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return "go"
	case ".ts":
		return "typescript"
	case ".tsx":
		return "tsx"
	case ".js", ".mjs", ".cjs":
		return "javascript"
	case ".jsx":
		return "jsx"
	case ".vue":
		return "vue"
	case ".py":
		return "python"
	case ".java":
		return "java"
	case ".kt", ".kts":
		return "kotlin"
	case ".rs":
		return "rust"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".hpp":
		return "cpp"
	case ".cs":
		return "csharp"
	case ".php":
		return "php"
	case ".rb":
		return "ruby"
	case ".swift":
		return "swift"
	case ".sql":
		return "sql"
	case ".md":
		return "markdown"
	case ".yaml", ".yml":
		return "yaml"
	case ".toml":
		return "toml"
	case ".sh", ".bash":
		return "shell"
	default:
		return "text"
	}
}
