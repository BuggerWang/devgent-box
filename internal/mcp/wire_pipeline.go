package mcp

import (
	"encoding/json"
	"fmt"

	"github.com/BuggerWang/devgent-box/internal/store"
)

// WireFormatKind identifies the serialization envelope delivered to an MCP client.
type WireFormatKind string

const (
	WireFormatTOON      WireFormatKind = "toon/v1"
	WireFormatJSON      WireFormatKind = "json"
	WireFormatFolded    WireFormatKind = "folded"
	WireFormatUnchanged WireFormatKind = "unchanged"
)

const (
	// wireFoldThresholdBytes gates lossy chunk folding on the *post-TOON* wire representation
	// (~3,000 tokens), preventing medium results (8–18 KB raw JSON that compress to <12 KB TOON)
	// from forcing an extra result_slice round-trip or inducing partial-sample agent bias.
	wireFoldThresholdBytes = 12 * 1024

	// fastPathFoldRawBytes skips intermediate TOON encoding when raw JSON is so large (>64 KB)
	// that even a 60% structural compression cannot fit under wireFoldThresholdBytes.
	fastPathFoldRawBytes = 64 * 1024

	// navigationEmergencyFoldBytes protects global workspace discovery maps from folding
	// under all normal project sizes while still bounding pathological payloads.
	navigationEmergencyFoldBytes = 48 * 1024
)

// WirePayload encapsulates the finalized wire text, telemetry accounting, and structured data.
type WirePayload struct {
	Text           string
	Format         WireFormatKind
	Rev            string
	ChunkID        string
	ResponseBytes  int
	EstTokens      int
	SavedTokens    int
	PrivacySummary string
	StructuredData any
}

func isNavigationDiscoveryTool(toolName string) bool {
	switch toolName {
	case "project_context", "env_compare", "env_schema", "hub_search_tools", "ext_search_tools":
		return true
	default:
		return false
	}
}

func appendSummaryTag(base, tag string) string {
	if tag == "" {
		return base
	}
	if base == "" {
		return tag
	}
	return base + " · " + tag
}

// finalizeToolPayload runs the unified lossless-first outbound pipeline shared by /mcp and Web Playground:
//  1. Revision ETag short-circuit (if_none_match) -> zero-loss 304 equivalent
//  2. Official TOON v4 lossless structural encoding
//  3. Post-TOON threshold check -> precision-safe chunk folding (head+tail preview & lossless result_slice)
func (s *Server) finalizeToolPayload(
	sessionID string,
	tok *store.TokenRecord,
	auditTool string,
	target string,
	baseSummary string,
	args map[string]any,
	rawData any,
) WirePayload {
	compact, _ := json.Marshal(rawData)
	owner := ownerOf(tok)

	// Stage 1: Revision fingerprint & conditional short-circuit.
	if rev, unchanged := CheckRevShortCircuit(sessionID, owner.tokenID, auditTool, args, compact); unchanged {
		msg := fmt.Sprintf("UNCHANGED rev=%s (state identical to prior response in session; omit if_none_match for full output)", rev)
		saved := 0
		if diff := estimateTokens(len(compact)) - estimateTokens(len(msg)); diff > 0 {
			saved = diff
		}
		return WirePayload{
			Text:           msg,
			Format:         WireFormatUnchanged,
			Rev:            rev,
			ResponseBytes:  len(msg),
			EstTokens:      estimateTokens(len(msg)),
			SavedTokens:    saved,
			PrivacySummary: appendSummaryTag(baseSummary, fmt.Sprintf("rev=%s unchanged (saved ~%d tok)", rev, saved)),
			StructuredData: rawData,
		}
	}

	foldCeiling := wireFoldThresholdBytes
	if isNavigationDiscoveryTool(auditTool) {
		foldCeiling = navigationEmergencyFoldBytes
	}

	// Stage 2: Attempt lossless TOON v4 compression first unless raw JSON exceeds fastPathFoldRawBytes.
	var (
		wireText   = string(compact)
		wireFormat = WireFormatJSON
		rev        = ShortRevHash(compact)
		toonSaved  = 0
		toonTag    = ""
	)
	if len(compact) <= fastPathFoldRawBytes {
		if toonTxt, toonRev, usedTOON, savedBytes := EncodeTOONPayload(auditTool, args, compact); usedTOON {
			wireText = toonTxt
			wireFormat = WireFormatTOON
			rev = toonRev
			toonSaved = estimateTokens(savedBytes)
			if len(compact) > 0 && toonSaved > 0 {
				pct := (savedBytes * 100) / len(compact)
				toonTag = fmt.Sprintf("toon -%d%% (saved ~%d tok)", pct, toonSaved)
			}
		}
	}

	// Stage 3: Fold ONLY if the post-TOON wire representation still exceeds foldCeiling.
	if auditTool != "result_slice" && len(wireText) > foldCeiling {
		foldedText, foldedObj, chunkID, foldSaved := s.foldPayloadWithThreshold(tok, auditTool, target, compact, foldCeiling)
		if chunkID != "" {
			return WirePayload{
				Text:           foldedText,
				Format:         WireFormatFolded,
				Rev:            rev,
				ChunkID:        chunkID,
				ResponseBytes:  len(foldedText),
				EstTokens:      estimateTokens(len(foldedText)),
				SavedTokens:    foldSaved,
				PrivacySummary: appendSummaryTag(baseSummary, fmt.Sprintf("folded %s (saved ~%d tok)", chunkID, foldSaved)),
				StructuredData: foldedObj,
			}
		}
	}

	return WirePayload{
		Text:           wireText,
		Format:         wireFormat,
		Rev:            rev,
		ResponseBytes:  len(wireText),
		EstTokens:      estimateTokens(len(wireText)),
		SavedTokens:    toonSaved,
		PrivacySummary: appendSummaryTag(baseSummary, toonTag),
		StructuredData: rawData,
	}
}
