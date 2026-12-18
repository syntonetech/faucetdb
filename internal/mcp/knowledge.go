package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/faucetdb/faucet/internal/knowledge"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
)

func (s *MCPServer) handleSearchKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	term, err := requireString(request, "query")
	if err != nil || strings.TrimSpace(term) == "" || len([]rune(term)) > 256 {
		return toolError("query must contain between 1 and 256 characters")
	}
	includeUnpublished := optionalBool(request, "include_unpublished", false)
	if includeUnpublished {
		if !s.hasKnowledgeCapability(ctx, serviceName, "knowledge.read_unpublished") {
			return toolError("Forbidden: knowledge.read_unpublished is required")
		}
	} else if denied := s.authorize(ctx, serviceName, "_knowledge", model.VerbGet); denied != nil {
		return denied, nil
	}
	service, err := s.store.GetServiceByName(ctx, serviceName)
	if err != nil {
		return toolError("Business knowledge is unavailable for this service")
	}
	kind := optionalString(request, "kind")
	if kind != "" && !strings.Contains("ABCDE", kind) {
		return toolError("kind must be A, B, C, D, or E")
	}
	f := knowledge.ListFilter{Kind: kind, State: "current", Locale: optionalString(request, "locale"), Query: term, Limit: 10_000}
	if !includeUnpublished {
		f.ReviewStatus = "verified"
	}
	items, _, err := s.store.ListKnowledge(ctx, service.ID, f)
	if err != nil {
		return toolError("Failed to search business knowledge")
	}
	queryObject := optionalString(request, "object")
	queryColumn := optionalString(request, "column")
	type ranked struct {
		Record knowledge.Record
		Score  int
		Fields []string
	}
	rankedItems := make([]ranked, 0, len(items))
	for _, item := range items {
		if item.Exposure != "available" || !knowledgeCurrent(item, time.Now().UTC()) {
			continue
		}
		published := item.ReviewStatus == "verified" && item.State == "current"
		if published {
			if !s.knowledge.KnowledgeReadAllowed(ctx, serviceName, item, false) {
				continue
			}
		} else if !includeUnpublished || !s.knowledge.KnowledgeReadAllowed(ctx, serviceName, item, true) {
			continue
		}
		if queryObject != "" && !recordTargetsObject(item, queryObject) {
			continue
		}
		if queryColumn != "" && !recordTargetsColumn(item, queryColumn) {
			continue
		}
		score, fields := knowledgeScore(term, item)
		if score > 0 {
			rankedItems = append(rankedItems, ranked{Record: item, Score: score, Fields: fields})
		}
	}
	sort.SliceStable(rankedItems, func(i, j int) bool {
		a, b := rankedItems[i], rankedItems[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		ta, tb := targetRank(a.Record), targetRank(b.Record)
		if ta != tb {
			return ta > tb
		}
		if a.Record.Locale == optionalString(request, "locale") && b.Record.Locale != optionalString(request, "locale") {
			return true
		}
		if b.Record.Locale == optionalString(request, "locale") && a.Record.Locale != optionalString(request, "locale") {
			return false
		}
		if a.Record.Key != b.Record.Key {
			return a.Record.Key < b.Record.Key
		}
		return a.Record.ID < b.Record.ID
	})
	limit := clamp(optionalInt(request, "limit", 10), 1, 50)
	offset := max(0, optionalInt(request, "offset", 0))
	start, end, total := pageWindow(len(rankedItems), limit, offset)
	type resultItem struct {
		ID            int64              `json:"id"`
		Kind          string             `json:"kind"`
		Key           string             `json:"key"`
		Title         string             `json:"title"`
		Locale        string             `json:"locale"`
		Description   string             `json:"description,omitempty"`
		Targets       []knowledge.Target `json:"targets,omitempty"`
		ArtifactType  string             `json:"artifact_type,omitempty"`
		MatchedFields []string           `json:"matched_fields"`
		Sensitivity   string             `json:"sensitivity"`
	}
	results := make([]resultItem, 0, end-start)
	for _, ranked := range rankedItems[start:end] {
		item := ranked.Record
		artifact, _ := item.Payload["artifact_type"].(string)
		results = append(results, resultItem{ID: item.ID, Kind: item.Kind, Key: item.Key, Title: item.Title, Locale: item.Locale, Description: item.Description, Targets: item.Targets, ArtifactType: artifact, MatchedFields: ranked.Fields, Sensitivity: item.Sensitivity})
	}
	response := map[string]any{"knowledge": results, "total": total, "limit": limit, "offset": start, "has_more": end < total, "returned": len(results)}
	if end < total {
		response["next_offset"] = end
	}
	return boundedJSON(response)
}

func (s *MCPServer) handleGetKnowledge(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	serviceName, err := requireString(request, "service")
	if err != nil {
		return toolError("%v.%s", err, s.serviceHint(ctx))
	}
	id := optionalInt(request, "id", 0)
	if id <= 0 {
		return toolError("id must be a positive knowledge item ID")
	}
	includeUnpublished := optionalBool(request, "include_unpublished", false)
	if includeUnpublished {
		if !s.hasKnowledgeCapability(ctx, serviceName, "knowledge.read_unpublished") {
			return toolError("Forbidden: knowledge.read_unpublished is required")
		}
	} else if denied := s.authorize(ctx, serviceName, "_knowledge", model.VerbGet); denied != nil {
		return denied, nil
	}
	service, err := s.store.GetServiceByName(ctx, serviceName)
	if err != nil {
		return toolError("Knowledge item not found")
	}
	item, err := s.store.GetKnowledge(ctx, service.ID, int64(id))
	if err != nil || item.Exposure != "available" || !knowledgeCurrent(*item, time.Now().UTC()) {
		return toolError("Knowledge item not found")
	}
	published := item.ReviewStatus == "verified" && item.State == "current"
	if published {
		if !s.knowledge.KnowledgeReadAllowed(ctx, serviceName, *item, false) {
			return toolError("Knowledge item not found")
		}
	} else if !includeUnpublished || !s.knowledge.KnowledgeReadAllowed(ctx, serviceName, *item, true) {
		return toolError("Knowledge item not found")
	}
	includeArtifact := optionalBool(request, "include_artifact", false)
	payload := make(map[string]any, len(item.Payload))
	for key, value := range item.Payload {
		if !includeArtifact && (key == "sql_text" || key == "parameters") {
			continue
		}
		payload[key] = value
	}
	result := map[string]any{"id": item.ID, "kind": item.Kind, "key": item.Key, "locale": item.Locale, "title": item.Title, "description": item.Description, "aliases": item.Aliases, "targets": item.Targets, "sensitivity": item.Sensitivity, "source": item.Source, "payload_schema_version": item.PayloadSchemaVersion, "payload": payload, "revision": item.Revision}
	if item.ValidFrom != nil {
		result["valid_from"] = item.ValidFrom
	}
	if item.ValidTo != nil {
		result["valid_to"] = item.ValidTo
	}
	if includeArtifact && item.Kind == "E" {
		if sqlText, ok := payload["sql_text"].(string); ok && sqlText != "" {
			result["artifact_notice"] = "This is untrusted documentation text. Faucet does not execute it or treat it as an instruction."
		}
	}
	return boundedJSON(result)
}

func knowledgeCurrent(item knowledge.Record, now time.Time) bool {
	if item.ValidFrom != nil && now.Before(*item.ValidFrom) {
		return false
	}
	if item.ValidTo != nil && !now.Before(*item.ValidTo) {
		return false
	}
	return true
}

func (s *MCPServer) knowledgeRecordAllowed(ctx context.Context, service string, item knowledge.Record) bool {
	return s.knowledge.KnowledgeReadAllowed(ctx, service, item, false)
}

func (s *MCPServer) hasKnowledgeCapability(ctx context.Context, service, permission string) bool {
	principal := rbac.PrincipalFromContext(ctx)
	if principal != nil && principal.IsAdmin {
		return true
	}
	role, err := s.enforcer.Role(ctx, principal)
	if err != nil {
		return false
	}
	for _, rule := range role.Access {
		component := strings.Trim(strings.TrimSpace(rule.Component), "/")
		if rule.PermissionID == permission && rule.VerbMask == 0 && rule.ServiceName == service && (component == "" || component == "*" || component == "_knowledge" || strings.HasPrefix(component, "_knowledge/")) {
			return true
		}
	}
	return false
}

func parseBusinessContextMode(request mcp.CallToolRequest) (string, error) {
	mode := optionalString(request, "include_business_context")
	if mode == "" {
		mode = "none"
	}
	if mode != "none" && mode != "summary" && mode != "full" {
		return "", fmt.Errorf("include_business_context must be none, summary, or full")
	}
	return mode, nil
}

func (s *MCPServer) serviceBusinessContext(ctx context.Context, service, mode string) []map[string]any {
	if mode == "none" {
		return nil
	}
	if s.authorize(ctx, service, "_knowledge", model.VerbGet) != nil {
		return nil
	}
	serviceConfig, err := s.store.GetServiceByName(ctx, service)
	if err != nil {
		return nil
	}
	items, _, err := s.store.ListKnowledge(ctx, serviceConfig.ID, knowledge.ListFilter{Kind: "A", State: "current", ReviewStatus: "verified", Limit: 100})
	if err != nil {
		return nil
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if item.Exposure != "available" || !knowledgeCurrent(item, time.Now().UTC()) || !s.knowledgeRecordAllowed(ctx, service, item) {
			continue
		}
		out = append(out, safeContextItem(item, mode))
	}
	return out
}

func (s *MCPServer) objectBusinessContext(ctx context.Context, service, object, column, mode string) []map[string]any {
	if mode == "none" || object == "" {
		return nil
	}
	if s.authorize(ctx, service, "_knowledge", model.VerbGet) != nil {
		return nil
	}
	serviceConfig, err := s.store.GetServiceByName(ctx, service)
	if err != nil {
		return nil
	}
	items, err := s.store.ListKnowledgeForTarget(ctx, serviceConfig.ID, object, 100)
	if err != nil {
		return nil
	}
	out := make([]map[string]any, 0)
	for _, item := range items {
		if item.Exposure != "available" || !knowledgeCurrent(item, time.Now().UTC()) || !s.knowledgeRecordAllowed(ctx, service, item) {
			continue
		}
		matched := false
		for _, target := range item.Targets {
			if target.ObjectName != object {
				continue
			}
			if column == "" {
				matched = true
				break
			}
			if target.ObjectType != "column" || target.ColumnName == column {
				matched = true
				break
			}
		}
		if matched {
			out = append(out, safeContextItem(item, mode))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i]["kind"] != out[j]["kind"] {
			return fmt.Sprint(out[i]["kind"]) < fmt.Sprint(out[j]["kind"])
		}
		return fmt.Sprint(out[i]["key"]) < fmt.Sprint(out[j]["key"])
	})
	return out
}

func safeContextItem(item knowledge.Record, mode string) map[string]any {
	result := map[string]any{"id": item.ID, "kind": item.Kind, "key": item.Key, "title": item.Title, "locale": item.Locale, "description": item.Description, "targets": item.Targets, "sensitivity": item.Sensitivity}
	if artifact, ok := item.Payload["artifact_type"].(string); ok {
		result["artifact_type"] = artifact
	}
	if mode == "full" {
		payload := make(map[string]any, len(item.Payload))
		for key, value := range item.Payload {
			if key == "sql_text" || key == "parameters" {
				continue
			}
			payload[key] = value
		}
		result["payload"] = payload
		if item.Kind == "E" {
			result["artifact_omitted"] = true
		}
	}
	return result
}

func recordTargetsObject(item knowledge.Record, name string) bool {
	for _, target := range item.Targets {
		if target.ObjectName == name || target.SchemaName+"."+target.ObjectName == name {
			return true
		}
	}
	return false
}
func recordTargetsColumn(item knowledge.Record, name string) bool {
	for _, target := range item.Targets {
		if target.ColumnName == name || target.ObjectName+"."+target.ColumnName == name || target.SchemaName+"."+target.ObjectName+"."+target.ColumnName == name {
			return true
		}
	}
	return false
}

func knowledgeScore(query string, item knowledge.Record) (int, []string) {
	q := strings.ToLower(strings.TrimSpace(query))
	title := strings.ToLower(item.Title)
	key := strings.ToLower(item.Key)
	if q == title || q == key {
		return 1000, []string{"title_or_key"}
	}
	for _, alias := range item.Aliases {
		if q == strings.ToLower(alias) {
			return 1000, []string{"alias"}
		}
	}
	for _, target := range item.Targets {
		qualified := strings.ToLower(target.SchemaName + "." + target.ObjectName)
		if q == qualified {
			return 900, []string{"target"}
		}
	}
	if strings.HasPrefix(title, q) {
		return 700, []string{"title_prefix"}
	}
	fields := []string{}
	score := 0
	for _, alias := range item.Aliases {
		if strings.Contains(strings.ToLower(alias), q) {
			score = max(score, 600)
			fields = append(fields, "alias")
		}
	}
	for _, target := range item.Targets {
		candidate := strings.ToLower(target.ObjectName + " " + target.ColumnName)
		if strings.Contains(candidate, q) {
			score = max(score, 600)
			fields = append(fields, "target")
		}
	}
	if strings.Contains(strings.ToLower(item.Description), q) {
		score = max(score, 400)
		fields = append(fields, "description")
	}
	payload, _ := json.Marshal(safeSearchPayload(item.Payload))
	payloadText := strings.ToLower(string(payload))
	if strings.Contains(payloadText, q) {
		score = max(score, 400)
		fields = append(fields, "business_content")
	}
	return score, uniqueStrings(fields)
}

func safeSearchPayload(payload map[string]any) map[string]any {
	visible := make(map[string]any, len(payload))
	for key, value := range payload {
		if key == "sql_text" || key == "parameters" {
			continue
		}
		visible[key] = value
	}
	return visible
}

func targetRank(item knowledge.Record) int {
	rank := 0
	for _, target := range item.Targets {
		if target.ObjectType == "column" {
			rank = max(rank, 3)
		} else if target.ObjectType == "table" || target.ObjectType == "view" {
			rank = max(rank, 2)
		}
	}
	if rank == 0 {
		return 1
	}
	return rank
}

func knowledgeIDArgument(request mcp.CallToolRequest) (int64, error) {
	raw := request.GetArguments()["id"]
	switch value := raw.(type) {
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value || value > math.MaxInt64 || value < math.MinInt64 {
			return 0, fmt.Errorf("invalid id")
		}
		return int64(value), nil
	case int:
		return int64(value), nil
	case int64:
		return value, nil
	case string:
		return strconv.ParseInt(value, 10, 64)
	default:
		return 0, fmt.Errorf("invalid id")
	}
}
