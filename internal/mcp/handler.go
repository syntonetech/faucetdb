package mcp

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/mark3labs/mcp-go/mcp"
)

// --------------------------------------------------------------------------
// Parameter extraction helpers
// --------------------------------------------------------------------------

// requireString extracts a required string argument from the tool request.
func requireString(request mcp.CallToolRequest, key string) (string, error) {
	val, err := request.RequireString(key)
	if err != nil {
		return "", fmt.Errorf("missing required parameter %q", key)
	}
	return val, nil
}

// optionalString extracts an optional string argument from the tool request.
func optionalString(request mcp.CallToolRequest, key string) string {
	return request.GetString(key, "")
}

// optionalInt extracts an optional integer argument from the tool request.
func optionalInt(request mcp.CallToolRequest, key string, defaultVal int) int {
	return request.GetInt(key, defaultVal)
}

func optionalBool(request mcp.CallToolRequest, key string, defaultVal bool) bool {
	args := request.GetArguments()
	if args == nil {
		return defaultVal
	}
	v, ok := args[key].(bool)
	if !ok {
		return defaultVal
	}
	return v
}

func uniqueStrings(items []string) []string {
	set := map[string]bool{}
	for _, v := range items {
		if v != "" {
			set[v] = true
		}
	}
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Strings(out)
	return out
}

// optionalStringSlice extracts an optional string slice argument from the tool request.
func optionalStringSlice(request mcp.CallToolRequest, key string) []string {
	return request.GetStringSlice(key, nil)
}

// getObjectArg extracts a map[string]interface{} argument from the tool request.
// Returns nil if the key is not present or not a map.
func getObjectArg(request mcp.CallToolRequest, key string) map[string]interface{} {
	args := request.GetArguments()
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok {
		return nil
	}
	m, ok := raw.(map[string]interface{})
	if !ok {
		return nil
	}
	return m
}

// getObjectSliceArg extracts a []map[string]interface{} argument from the tool request.
// Returns nil if the key is not present or not the expected type.
func getObjectSliceArg(request mcp.CallToolRequest, key string) []map[string]interface{} {
	args := request.GetArguments()
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok {
		return nil
	}
	slice, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	result := make([]map[string]interface{}, 0, len(slice))
	for _, item := range slice {
		m, ok := item.(map[string]interface{})
		if !ok {
			return nil
		}
		result = append(result, m)
	}
	return result
}

// getAnySliceArg extracts a []interface{} argument from the tool request.
// Returns nil if the key is not present.
func getAnySliceArg(request mcp.CallToolRequest, key string) []interface{} {
	args := request.GetArguments()
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok {
		return nil
	}
	slice, ok := raw.([]interface{})
	if !ok {
		return nil
	}
	return slice
}

// --------------------------------------------------------------------------
// Response builders
// --------------------------------------------------------------------------

// successJSON marshals data to JSON and returns it as a tool result.
func successJSON(data interface{}) (*mcp.CallToolResult, error) {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("failed to marshal response: %w", err)
	}
	return mcp.NewToolResultText(string(b)), nil
}

const (
	mcpResponseBudgetBytes    = 1 << 20
	mcpToolPayloadBudgetBytes = mcpResponseBudgetBytes - 4096
	mcpFieldBudgetBytes       = 16 << 10
)

// boundedJSON preserves a valid JSON envelope and complete list items while
// enforcing the UTF-8 byte budget. It reports any items removed from a page.
func boundedJSON(data map[string]interface{}) (*mcp.CallToolResult, error) {
	return boundedJSONValue(data)
}

func boundedJSONValue(value interface{}) (*mcp.CallToolResult, error) {
	encode := func(v interface{}) ([]byte, error) { return json.MarshalIndent(v, "", "  ") }
	b, err := encode(value)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal response: %w", err)
	}
	if len(b) > mcpToolPayloadBudgetBytes {
		var normalized interface{}
		if json.Unmarshal(b, &normalized) == nil {
			value = normalized
			b, err = encode(value)
			if err != nil {
				return nil, err
			}
		}
	}
	truncatedFields := []string{}
	if len(b) > mcpToolPayloadBudgetBytes && truncateNestedText(value, "", &truncatedFields) {
		if data, ok := value.(map[string]interface{}); ok {
			data["truncated"] = true
			data["truncation_reason"] = "field_byte_budget"
			data["truncated_fields"] = uniqueStrings(truncatedFields)
		}
		b, err = encode(value)
		if err != nil {
			return nil, err
		}
	}
	for len(b) > mcpToolPayloadBudgetBytes {
		removed := false
		data, _ := value.(map[string]interface{})
		for _, key := range []string{"records", "objects", "matches", "tables"} {
			if data == nil {
				break
			}
			items, ok := data[key].([]interface{})
			if !ok {
				continue
			}
			if len(items) == 0 {
				continue
			}
			data[key] = items[:len(items)-1]
			if key == "records" {
				data["returned_rows"] = len(items) - 1
				data["count"] = len(items) - 1
			}
			if key == "records" || key == "objects" || key == "matches" {
				if offset, ok := data["offset"].(float64); ok {
					data["next_offset"] = int(offset) + len(items) - 1
				}
			}
			data["truncated"] = true
			data["truncation_reason"] = "response_byte_budget"
			data["has_more"] = true
			removed = true
			break
		}
		if !removed {
			removed = trimNestedMetadata(value)
			if !removed {
				return mcp.NewToolResultError("Response exceeds the configured 1 MiB budget; narrow the request or select fewer fields."), nil
			}
			if data != nil {
				data["truncated"] = true
				data["truncation_reason"] = "response_byte_budget"
			}
		}
		b, err = encode(value)
		if err != nil {
			return nil, fmt.Errorf("failed to marshal response: %w", err)
		}
	}
	data, _ := value.(map[string]interface{})
	if data != nil {
		if _, ok := data["returned_bytes"]; ok {
			for i := 0; i < 3; i++ {
				data["returned_bytes"] = len(b)
				next, e := encode(data)
				if e != nil {
					return nil, e
				}
				if len(next) == len(b) {
					b = next
					break
				}
				b = next
			}
		}
	}
	return mcp.NewToolResultText(string(b)), nil
}

func truncateNestedText(value interface{}, path string, changed *[]string) bool {
	switch v := value.(type) {
	case map[string]interface{}:
		any := false
		for k, child := range v {
			next := k
			if path != "" {
				next = path + "." + k
			}
			if s, ok := child.(string); ok && (k == "comment" || k == "description" || k == "predicate" || k == "default") {
				if out, cut := truncateUTF8(s, mcpFieldBudgetBytes); cut {
					v[k] = out + "…[truncated]"
					*changed = append(*changed, next)
					any = true
				}
			} else if truncateNestedText(child, next, changed) {
				any = true
			}
		}
		return any
	case []interface{}:
		any := false
		for i, child := range v {
			if truncateNestedText(child, fmt.Sprintf("%s[%d]", path, i), changed) {
				any = true
			}
		}
		return any
	default:
		return false
	}
}

func trimNestedMetadata(value interface{}) bool {
	obj, ok := value.(map[string]interface{})
	if !ok {
		return false
	}
	for _, key := range []string{"columns", "indexes", "foreign_keys", "matches"} {
		if items, ok := obj[key].([]interface{}); ok && len(items) > 0 {
			obj[key] = items[:len(items)-1]
			sections, _ := obj["omitted_sections"].([]interface{})
			obj["omitted_sections"] = append(sections, key)
			return true
		}
	}
	for _, child := range obj {
		switch v := child.(type) {
		case map[string]interface{}:
			if trimNestedMetadata(v) {
				return true
			}
		case []interface{}:
			for _, item := range v {
				if trimNestedMetadata(item) {
					return true
				}
			}
		}
	}
	return false
}

func responseJSONSize(data interface{}) int {
	b, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return 0
	}
	return len(b)
}

func truncateUTF8(s string, maxBytes int) (string, bool) {
	if len(s) <= maxBytes {
		return s, false
	}
	end := maxBytes
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return strings.ToValidUTF8(s[:end], "�"), true
}

// toolError returns a tool-level error result. Errors returned this way are
// visible to the LLM so it can self-correct; they do NOT terminate the MCP
// session.
func toolError(format string, args ...interface{}) (*mcp.CallToolResult, error) {
	return mcp.NewToolResultError(sanitizeMCPError(fmt.Sprintf(format, args...))), nil
}

var (
	credentialAssignment = regexp.MustCompile(`(?i)((?:password|passwd|pwd|passphrase|secret|token)\s*[:=]\s*)(?:"[^"]*"|'[^']*'|[^\s;,]+)`)
	urlCredential        = regexp.MustCompile(`(?i)(://[^:/@\s]+:)[^/@\s]+(@)`)
	jwtLike              = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	apiKeyLike           = regexp.MustCompile(`\bfaucet_[A-Za-z0-9_-]{8,}\b`)
	windowsPath          = regexp.MustCompile(`(?i)(?:[A-Z]:\\|\\\\)[^\s\r\n\t,;]+`)
)

// sanitizeMCPError keeps ordinary database diagnostics while removing common
// credential and host-path formats before they are returned to remote clients.
func sanitizeMCPError(message string) string {
	message = credentialAssignment.ReplaceAllString(message, "$1[redacted]")
	message = urlCredential.ReplaceAllString(message, "$1[redacted]$2")
	message = jwtLike.ReplaceAllString(message, "[redacted token]")
	message = apiKeyLike.ReplaceAllString(message, "[redacted key]")
	return windowsPath.ReplaceAllString(message, "[redacted path]")
}

// clamp constrains val to [min, max].
func clamp(val, min, max int) int {
	if val < min {
		return min
	}
	if val > max {
		return max
	}
	return val
}
