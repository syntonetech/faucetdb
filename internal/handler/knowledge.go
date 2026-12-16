package handler

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/knowledge"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/rbac"
)

const knowledgeRequestLimit = 1 << 20

type KnowledgeHandler struct {
	store    *config.Store
	registry *connector.Registry
}

func NewKnowledgeHandler(store *config.Store, registry *connector.Registry) *KnowledgeHandler {
	return &KnowledgeHandler{store: store, registry: registry}
}

func (h *KnowledgeHandler) List(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	limit := queryInt(r, "limit", 50)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	f := knowledge.ListFilter{Kind: r.URL.Query().Get("kind"), State: r.URL.Query().Get("state"), ReviewStatus: r.URL.Query().Get("review_status"), Locale: r.URL.Query().Get("locale"), Target: r.URL.Query().Get("target"), Query: r.URL.Query().Get("q"), Limit: limit, Offset: queryInt(r, "offset", 0)}
	if len([]rune(f.Query)) > 256 {
		writeError(w, http.StatusBadRequest, "search query cannot exceed 256 characters")
		return
	}
	items, total, err := h.store.ListKnowledge(r.Context(), service.ID, f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list business knowledge")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": max(0, f.Offset), "has_more": f.Offset+len(items) < total})
	_ = actor
}

func (h *KnowledgeHandler) Get(w http.ResponseWriter, r *http.Request) {
	service, _, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid knowledge id")
		return
	}
	item, err := h.store.GetKnowledge(r.Context(), service.ID, id)
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "knowledge item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read business knowledge")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

type knowledgeWriteRequest struct {
	Item       knowledge.ExchangeItem `json:"item"`
	Revision   int64                  `json:"revision,omitempty"`
	Approve    bool                   `json:"approve,omitempty"`
	ReviewNote string                 `json:"review_note,omitempty"`
}

func (h *KnowledgeHandler) Create(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	var req knowledgeWriteRequest
	if !h.decodeRequest(w, r, knowledgeRequestLimit, &req) {
		return
	}
	if !validReviewNote(req.ReviewNote) {
		writeError(w, http.StatusBadRequest, "review_note cannot exceed 512 characters")
		return
	}
	if err := validateOne(req.Item, service); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid knowledge item", "issues": []knowledge.ValidationIssue{{Pointer: "/item", Message: err.Error()}}})
		return
	}
	fingerprints, state, err := h.validateTargets(r.Context(), service, req.Item)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	item, err := h.store.CreateKnowledge(r.Context(), service.ID, req.Item, fingerprints, actor.AdminID, req.Approve, req.ReviewNote, state)
	if errors.Is(err, config.ErrKnowledgeConflict) || strings.Contains(strings.ToLower(fmt.Sprint(err)), "unique") {
		writeError(w, http.StatusConflict, "knowledge natural key already exists")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save business knowledge")
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *KnowledgeHandler) Update(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid knowledge id")
		return
	}
	var req knowledgeWriteRequest
	if !h.decodeRequest(w, r, knowledgeRequestLimit, &req) {
		return
	}
	if !validReviewNote(req.ReviewNote) {
		writeError(w, http.StatusBadRequest, "review_note cannot exceed 512 characters")
		return
	}
	if req.Revision <= 0 {
		writeError(w, http.StatusBadRequest, "revision is required")
		return
	}
	if err := validateOne(req.Item, service); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid knowledge item", "issues": []knowledge.ValidationIssue{{Pointer: "/item", Message: err.Error()}}})
		return
	}
	fingerprints, state, err := h.validateTargets(r.Context(), service, req.Item)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	item, err := h.store.UpdateKnowledge(r.Context(), service.ID, id, req.Revision, req.Item, fingerprints, actor.AdminID, req.Approve, req.ReviewNote, state)
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "knowledge item not found")
		return
	}
	if errors.Is(err, config.ErrKnowledgeConflict) {
		writeError(w, http.StatusConflict, "revision conflict; reload and preview the change")
		return
	}
	if strings.Contains(strings.ToLower(fmt.Sprint(err)), "unique") {
		writeError(w, http.StatusConflict, "knowledge natural key already exists")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to update business knowledge")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *KnowledgeHandler) Delete(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid knowledge id")
		return
	}
	revision := queryInt64(r, "revision")
	if revision <= 0 {
		writeError(w, http.StatusBadRequest, "revision query parameter is required")
		return
	}
	err = h.store.DeleteKnowledge(r.Context(), service.ID, id, revision, actor.AdminID)
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "knowledge item not found")
		return
	}
	if errors.Is(err, config.ErrKnowledgeConflict) {
		writeError(w, http.StatusConflict, "revision conflict; reload before deleting")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to retire business knowledge")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "state": "retired"})
}

func (h *KnowledgeHandler) Export(w http.ResponseWriter, r *http.Request) {
	service, _, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	limit := 10_000
	items, total, err := h.store.ListKnowledge(r.Context(), service.ID, knowledge.ListFilter{Kind: r.URL.Query().Get("kind"), Locale: r.URL.Query().Get("locale"), Target: r.URL.Query().Get("target"), Limit: limit, Offset: 0})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to export business knowledge")
		return
	}
	if total > limit {
		writeError(w, http.StatusRequestEntityTooLarge, "export scope exceeds 10,000 items; narrow it with kind, locale, or target filters")
		return
	}
	exchange := make([]knowledge.ExchangeItem, 0, len(items))
	for _, item := range items {
		if item.State != "retired" || r.URL.Query().Get("include_retired") == "true" {
			exchange = append(exchange, item.ExchangeItem)
		}
	}
	file := knowledge.ExchangeFile{Format: knowledge.Format, SchemaVersion: knowledge.SchemaVersion, ExportedAt: time.Now().UTC().Format(time.RFC3339Nano), Service: knowledge.ServiceIdentity{Name: service.Name, Driver: service.Driver, SchemaName: service.Schema}, Items: exchange}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="faucet-business-knowledge-1.0.0.json"`)
	_ = json.NewEncoder(w).Encode(file)
}

type importPreviewRequest struct {
	File json.RawMessage `json:"file"`
}

func (h *KnowledgeHandler) ImportPreview(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	body, err := h.readBody(w, r, knowledge.MaxImportBytes)
	if err != nil {
		return
	}
	file, issues := knowledge.ValidateExchange(body)
	if len(issues) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "import validation failed", "issues": issues})
		return
	}
	if err := matchServiceIdentity(file.Service, service); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "service identity mismatch", "issues": []knowledge.ValidationIssue{{Pointer: "/service", Message: err.Error()}}})
		return
	}
	plan := knowledge.ImportPlan{Items: make([]knowledge.PlanItem, 0, len(file.Items))}
	preview := make([]knowledge.ImportPreviewItem, 0, len(file.Items))
	seen := map[string]bool{}
	duplicateCandidates, err := h.store.FindKnowledgeDuplicates(r.Context(), service.ID, file.Items)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to inspect duplicate knowledge")
		return
	}
	firstImportKeyByFingerprint := make(map[string]string, len(file.Items))
	var targetSchema *model.Schema
	needsSchema := false
	for _, item := range file.Items {
		if len(item.Targets) > 0 {
			needsSchema = true
			break
		}
	}
	var schemaErr error
	if needsSchema {
		targetSchema, schemaErr = h.currentSchema(r.Context(), service)
	}
	if schemaErr != nil {
		for _, item := range file.Items {
			if len(item.Targets) > 0 && item.Kind != "E" {
				writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "target validation failed", "issues": []knowledge.ValidationIssue{{Pointer: "/items", Message: "cannot verify target objects while the data source is unavailable"}}})
				return
			}
		}
	}
	for _, item := range file.Items {
		fingerprints := map[int]string{}
		state := "current"
		var err error
		if len(item.Targets) > 0 {
			if schemaErr != nil {
				state = "stale"
			} else {
				fingerprints, state, err = validateTargetsAgainstSchema(item, targetSchema)
			}
		}
		if err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "target validation failed", "issues": []knowledge.ValidationIssue{{Pointer: "/items", Message: err.Error()}}})
			return
		}
		key := item.Key + "\x00" + item.Locale
		if seen[key] {
			writeError(w, http.StatusUnprocessableEntity, "duplicate natural key in import")
			return
		}
		seen[key] = true
		fingerprint, err := knowledge.DuplicateFingerprint(item)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to fingerprint knowledge")
			return
		}
		candidates := make([]knowledge.DuplicateCandidate, 0, len(duplicateCandidates[fingerprint])+1)
		for _, candidate := range duplicateCandidates[fingerprint] {
			candidates = append(candidates, candidate)
		}
		if firstKey := firstImportKeyByFingerprint[fingerprint]; firstKey != "" {
			candidates = append(candidates, knowledge.DuplicateCandidate{Key: firstKey, State: "in_import"})
		} else {
			firstImportKeyByFingerprint[fingerprint] = item.Key
		}
		hash, _ := exchangeHash(item)
		entry := knowledge.PlanItem{Item: item, Fingerprints: fingerprints, State: state}
		existing, err := h.store.GetKnowledgeByKey(r.Context(), service.ID, item.Key, item.Locale)
		if errors.Is(err, config.ErrNotFound) {
			entry.Action = "create"
			preview = append(preview, knowledge.ImportPreviewItem{Key: item.Key, Kind: item.Kind, Title: item.Title, Action: "create", Sensitivity: item.Sensitivity, Targets: item.Targets, DuplicateCandidates: candidates})
		} else if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to inspect existing knowledge")
			return
		} else {
			entry.ExistingID = existing.ID
			entry.ExpectedRevision = existing.Revision
			entry.ExistingHash = existing.ContentSHA256
			if existing.ContentSHA256 == hash {
				entry.Action = "unchanged"
			} else {
				entry.Action = "update"
			}
			filteredCandidates := candidates[:0]
			for _, candidate := range candidates {
				if candidate.ID != existing.ID {
					filteredCandidates = append(filteredCandidates, candidate)
				}
			}
			preview = append(preview, knowledge.ImportPreviewItem{Key: item.Key, Kind: item.Kind, Title: item.Title, Action: entry.Action, Sensitivity: item.Sensitivity, ExistingSensitivity: existing.Sensitivity, Targets: item.Targets, ChangedFields: changedKnowledgeFields(existing.ExchangeItem, item), DuplicateCandidates: filteredCandidates, ExistingID: existing.ID, ExpectedRevision: existing.Revision})
		}
		plan.Items = append(plan.Items, entry)
	}
	token, err := newKnowledgeToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create import plan")
		return
	}
	sum := sha256.Sum256(body)
	digest := hex.EncodeToString(sum[:])
	if err := h.store.PutKnowledgePlan(r.Context(), token, service.ID, actor.AdminID, "import", digest, plan, 15*time.Minute); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save import preview")
		return
	}
	counts := map[string]int{"create": 0, "update": 0, "unchanged": 0, "duplicate_candidates": 0}
	for _, it := range preview {
		counts[it.Action]++
		if len(it.DuplicateCandidates) > 0 {
			counts["duplicate_candidates"]++
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan_token": token, "file_sha256": digest, "expires_in_seconds": 900, "service": service.Name, "counts": counts, "items": preview, "requires_explicit_approval": true})
}

type importApplyRequest struct {
	PlanToken  string `json:"plan_token"`
	FileSHA256 string `json:"file_sha256"`
	Approve    bool   `json:"approve"`
	ReviewNote string `json:"review_note,omitempty"`
}

func (h *KnowledgeHandler) ImportApply(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	var req importApplyRequest
	if !h.decodeRequest(w, r, knowledgeRequestLimit, &req) {
		return
	}
	if req.PlanToken == "" || req.FileSHA256 == "" {
		writeError(w, http.StatusBadRequest, "plan_token and file_sha256 are required")
		return
	}
	if !validReviewNote(req.ReviewNote) {
		writeError(w, http.StatusBadRequest, "review_note cannot exceed 512 characters")
		return
	}
	var plan knowledge.ImportPlan
	digest, err := h.store.GetKnowledgePlan(r.Context(), req.PlanToken, service.ID, actor.AdminID, "import", &plan)
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusGone, "import preview expired or already applied")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load import preview")
		return
	}
	if digest != req.FileSHA256 {
		writeError(w, http.StatusConflict, "file digest does not match the preview")
		return
	}
	if err := h.store.ApplyKnowledgeImport(r.Context(), req.PlanToken, service.ID, actor.AdminID, plan, req.Approve, req.ReviewNote); errors.Is(err, config.ErrKnowledgeConflict) {
		writeError(w, http.StatusConflict, "knowledge changed after preview; create a new preview")
		return
	} else if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusGone, "import preview expired or already applied")
		return
	} else if strings.Contains(strings.ToLower(fmt.Sprint(err)), "unique") {
		writeError(w, http.StatusConflict, "knowledge natural key changed during import; create a new preview")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "import transaction failed; no items were applied")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"applied": len(plan.Items), "approved": req.Approve, "atomic": true})
}

type reviewPreviewRequest struct {
	Action       string  `json:"action"`
	IDs          []int64 `json:"ids,omitempty"`
	Kind         string  `json:"kind,omitempty"`
	State        string  `json:"state,omitempty"`
	ReviewStatus string  `json:"review_status,omitempty"`
	TargetObject string  `json:"target_object,omitempty"`
	Query        string  `json:"q,omitempty"`
}

func (h *KnowledgeHandler) ReviewPreview(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	var req reviewPreviewRequest
	if !h.decodeRequest(w, r, knowledgeRequestLimit, &req) {
		return
	}
	if req.Action != "approve" && req.Action != "revoke" {
		writeError(w, http.StatusBadRequest, "action must be approve or revoke")
		return
	}
	if len([]rune(req.Query)) > 256 || len([]rune(req.TargetObject)) > 256 {
		writeError(w, http.StatusBadRequest, "review filters cannot exceed 256 characters")
		return
	}
	if len(req.IDs) > 10_000 {
		writeError(w, http.StatusRequestEntityTooLarge, "at most 10,000 items may be reviewed in one operation")
		return
	}
	hasFilters := req.Kind != "" || req.State != "" || req.ReviewStatus != "" || req.TargetObject != "" || req.Query != ""
	if len(req.IDs) == 0 && !hasFilters {
		writeError(w, http.StatusBadRequest, "review scope must specify IDs or at least one filter")
		return
	}
	scope := knowledge.ListFilter{Kind: req.Kind, State: req.State, ReviewStatus: req.ReviewStatus, Target: req.TargetObject, Query: req.Query, Limit: 10_001}
	matchedItems := map[int64]knowledge.Record{}
	if len(req.IDs) == 0 || hasFilters {
		items, matchedCount, err := h.store.ListKnowledge(r.Context(), service.ID, scope)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to resolve review scope")
			return
		}
		if matchedCount > 10_000 {
			writeError(w, http.StatusRequestEntityTooLarge, "review scope exceeds 10,000 items; narrow the filters")
			return
		}
		for _, item := range items {
			matchedItems[item.ID] = item
		}
	}
	selected := map[int64]knowledge.Record{}
	if len(req.IDs) == 0 {
		selected = matchedItems
	}
	if len(req.IDs) > 0 {
		for _, id := range req.IDs {
			item, err := h.store.GetKnowledge(r.Context(), service.ID, id)
			if errors.Is(err, config.ErrNotFound) {
				writeError(w, http.StatusNotFound, "review item not found in this service")
				return
			}
			if err != nil {
				writeError(w, http.StatusInternalServerError, "failed to load review scope")
				return
			}
			if hasFilters {
				if _, matched := matchedItems[id]; !matched {
					writeError(w, http.StatusConflict, "selected IDs do not satisfy the declared review filters")
					return
				}
			}
			if req.Kind != "" && item.Kind != req.Kind || req.State != "" && item.State != req.State || req.ReviewStatus != "" && item.ReviewStatus != req.ReviewStatus || req.TargetObject != "" && !recordHasTarget(*item, req.TargetObject) {
				writeError(w, http.StatusConflict, "selected IDs do not satisfy the declared review filters")
				return
			}
			selected[id] = *item
		}
	}
	if len(selected) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "review scope matched no knowledge items")
		return
	}
	ids := make([]int64, 0, len(selected))
	for id := range selected {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	revisions := map[string]int64{}
	summary := make([]map[string]any, 0, len(selected))
	for _, id := range ids {
		item := selected[id]
		revisions[strconv.FormatInt(id, 10)] = item.Revision
		summary = append(summary, map[string]any{"id": id, "key": item.Key, "kind": item.Kind, "revision": item.Revision, "review_status": item.ReviewStatus})
	}
	plan := knowledge.ReviewPlan{Action: req.Action, IDs: ids, Revisions: revisions}
	token, err := newKnowledgeToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create review plan")
		return
	}
	if err := h.store.PutKnowledgePlan(r.Context(), token, service.ID, actor.AdminID, "review", "", plan, 10*time.Minute); err != nil {
		writeError(w, http.StatusInternalServerError, "could not save review preview")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"plan_token": token, "action": req.Action, "count": len(ids), "items": summary, "expires_in_seconds": 600, "scope_is_explicit": true})
}

type reviewApplyRequest struct {
	PlanToken string `json:"plan_token"`
}

func (h *KnowledgeHandler) ReviewApply(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	var req reviewApplyRequest
	if !h.decodeRequest(w, r, knowledgeRequestLimit, &req) {
		return
	}
	if req.PlanToken == "" {
		writeError(w, http.StatusBadRequest, "plan_token is required")
		return
	}
	var plan knowledge.ReviewPlan
	if _, err := h.store.GetKnowledgePlan(r.Context(), req.PlanToken, service.ID, actor.AdminID, "review", &plan); errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusGone, "review preview expired or already applied")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load review preview")
		return
	}
	if err := h.store.ApplyKnowledgeReview(r.Context(), req.PlanToken, service.ID, actor.AdminID, plan); errors.Is(err, config.ErrKnowledgeConflict) {
		writeError(w, http.StatusConflict, "one or more revisions changed after preview")
		return
	} else if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusGone, "review preview expired or already applied")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "review transaction failed")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": len(plan.IDs), "action": plan.Action, "atomic": true})
}

func (h *KnowledgeHandler) DriftScan(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	const pageSize = 1000
	const responseItems = 1000
	stale := make([]map[string]any, 0)
	staleCount, checked := 0, 0
	type driftCandidate struct {
		id       int64
		revision int64
		key      string
	}
	candidates := make([]driftCandidate, 0)
	var targetSchema *model.Schema
	for offset := 0; ; offset += pageSize {
		items, total, err := h.store.ListKnowledge(r.Context(), service.ID, knowledge.ListFilter{State: "current", Limit: pageSize, Offset: offset})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to list knowledge")
			return
		}
		checked += len(items)
		for _, item := range items {
			if item.State != "current" || len(item.Targets) == 0 {
				continue
			}
			if targetSchema == nil {
				targetSchema, err = h.currentSchema(r.Context(), service)
				if err != nil {
					writeError(w, http.StatusServiceUnavailable, "data source is unavailable; no knowledge was marked stale")
					return
				}
			}
			fingerprints, state, validateErr := validateTargetsAgainstSchema(item.ExchangeItem, targetSchema)
			changed := false
			for i, target := range item.Targets {
				if target.Fingerprint != "" && fingerprints[i] != target.Fingerprint {
					changed = true
				}
			}
			if validateErr != nil || state == "stale" || changed {
				candidates = append(candidates, driftCandidate{id: item.ID, revision: item.Revision, key: item.Key})
			}
		}
		if offset+len(items) >= total || len(items) == 0 {
			break
		}
	}
	for _, candidate := range candidates {
		if err := h.store.MarkKnowledgeStale(r.Context(), service.ID, candidate.id, candidate.revision, actor.AdminID); err != nil {
			if errors.Is(err, config.ErrKnowledgeConflict) {
				continue
			}
			writeError(w, http.StatusInternalServerError, "failed to record object drift")
			return
		}
		staleCount++
		if len(stale) < responseItems {
			stale = append(stale, map[string]any{"id": candidate.id, "key": candidate.key, "reason": "target is missing or schema fingerprint changed"})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"stale_count": staleCount, "items": stale, "returned": len(stale), "truncated": staleCount > len(stale), "checked": checked})
}

type retargetRequest struct {
	Revision   int64              `json:"revision"`
	Targets    []knowledge.Target `json:"targets"`
	Approve    bool               `json:"approve,omitempty"`
	ReviewNote string             `json:"review_note,omitempty"`
}

func (h *KnowledgeHandler) Retarget(w http.ResponseWriter, r *http.Request) {
	service, actor, ok := h.serviceAndActor(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid knowledge id")
		return
	}
	var req retargetRequest
	if !h.decodeRequest(w, r, knowledgeRequestLimit, &req) {
		return
	}
	old, err := h.store.GetKnowledge(r.Context(), service.ID, id)
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "knowledge item not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to read knowledge")
		return
	}
	if req.Revision <= 0 || req.Revision != old.Revision {
		writeError(w, http.StatusConflict, "revision conflict")
		return
	}
	item := old.ExchangeItem
	item.Targets = req.Targets
	if !validReviewNote(req.ReviewNote) {
		writeError(w, http.StatusBadRequest, "review_note cannot exceed 512 characters")
		return
	}
	if err := validateOne(item, service); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "invalid knowledge targets", "issues": []knowledge.ValidationIssue{{Pointer: "/targets", Message: err.Error()}}})
		return
	}
	fingerprints, state, err := h.validateTargets(r.Context(), service, item)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	updated, err := h.store.UpdateKnowledge(r.Context(), service.ID, id, req.Revision, item, fingerprints, actor.AdminID, req.Approve, req.ReviewNote, state)
	if errors.Is(err, config.ErrKnowledgeConflict) {
		writeError(w, http.StatusConflict, "revision conflict")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to rebind targets")
		return
	}
	_ = h.store.AuditKnowledge(r.Context(), service.ID, id, actor.AdminID, "rebind_targets", item.Key, req.Revision, updated.Revision, old.ContentSHA256, updated.ContentSHA256, map[string]any{"targets": len(req.Targets)})
	writeJSON(w, http.StatusOK, updated)
}

func validReviewNote(note string) bool { return len([]rune(note)) <= 512 }

func (h *KnowledgeHandler) serviceAndActor(w http.ResponseWriter, r *http.Request) (*model.ServiceConfig, *rbac.Principal, bool) {
	principal := rbac.PrincipalFromContext(r.Context())
	if principal == nil || !principal.IsAdmin || principal.AdminID <= 0 {
		writeError(w, http.StatusForbidden, "administrator session required")
		return nil, nil, false
	}
	service, err := h.store.GetServiceByName(r.Context(), chi.URLParam(r, "serviceName"))
	if errors.Is(err, config.ErrNotFound) {
		writeError(w, http.StatusNotFound, "data source not found")
		return nil, nil, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load data source")
		return nil, nil, false
	}
	return service, principal, true
}

func (h *KnowledgeHandler) decodeRequest(w http.ResponseWriter, r *http.Request, maxBytes int64, dst any) bool {
	body, err := h.readBody(w, r, maxBytes)
	if err != nil {
		return false
	}
	root, err := knowledge.DecodeUniqueJSON(body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return false
	}
	normalized, err := json.Marshal(root)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(normalized))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request fields")
		return false
	}
	return true
}

func (h *KnowledgeHandler) readBody(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("request exceeds %d bytes", maxBytes))
		} else {
			writeError(w, http.StatusBadRequest, "could not read request body")
		}
		return nil, err
	}
	return data, nil
}

func validateOne(item knowledge.ExchangeItem, service *model.ServiceConfig) error {
	file := knowledge.ExchangeFile{Format: knowledge.Format, SchemaVersion: knowledge.SchemaVersion, ExportedAt: time.Now().UTC().Format(time.RFC3339Nano), Service: knowledge.ServiceIdentity{Name: service.Name, Driver: service.Driver, SchemaName: service.Schema}, Items: []knowledge.ExchangeItem{item}}
	data, err := json.Marshal(file)
	if err != nil {
		return err
	}
	_, issues := knowledge.ValidateExchange(data)
	if len(issues) > 0 {
		return errors.New(issues[0].Message)
	}
	return nil
}

func matchServiceIdentity(identity knowledge.ServiceIdentity, service *model.ServiceConfig) error {
	if identity.Name != service.Name {
		return errors.New("service.name must match the destination service")
	}
	if !strings.EqualFold(identity.Driver, service.Driver) {
		return errors.New("service.driver does not match the destination")
	}
	if identity.SchemaName != service.Schema {
		return errors.New("service.schema_name does not match the destination")
	}
	return nil
}

func (h *KnowledgeHandler) validateTargets(ctx context.Context, service *model.ServiceConfig, item knowledge.ExchangeItem) (map[int]string, string, error) {
	fingerprints := map[int]string{}
	if len(item.Targets) == 0 {
		return fingerprints, "current", nil
	}
	schema, err := h.currentSchema(ctx, service)
	if err != nil {
		if item.Kind == "E" {
			return fingerprints, "stale", nil
		}
		return nil, "", err
	}
	return validateTargetsAgainstSchema(item, schema)
}

func (h *KnowledgeHandler) currentSchema(ctx context.Context, service *model.ServiceConfig) (*model.Schema, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	leaseCtx, _, release, err := h.registry.AcquireContext(ctx, service.Name)
	if err != nil {
		return nil, fmt.Errorf("cannot verify target objects while the data source is unavailable: %w", err)
	}
	defer release()
	conn, err := h.registry.GetContext(leaseCtx, service.Name)
	if err != nil {
		return nil, err
	}
	schema, err := conn.IntrospectSchema(leaseCtx)
	if err != nil {
		return nil, fmt.Errorf("could not inspect target schema: %w", err)
	}
	return schema, nil
}

func validateTargetsAgainstSchema(item knowledge.ExchangeItem, schema *model.Schema) (map[int]string, string, error) {
	fingerprints := make(map[int]string, len(item.Targets))
	if len(item.Targets) == 0 {
		return fingerprints, "current", nil
	}
	tables := append(append([]model.TableSchema{}, schema.Tables...), schema.Views...)
	resolved := make([]*model.TableSchema, len(item.Targets))
	missing := false
	for i, target := range item.Targets {
		for j := range tables {
			table := &tables[j]
			if table.Schema == target.SchemaName && table.Name == target.ObjectName && (target.ObjectType == "column" || table.Type == target.ObjectType) {
				resolved[i] = table
				break
			}
		}
		if resolved[i] == nil {
			missing = true
			continue
		}
		if target.ObjectType == "column" && !hasColumn(resolved[i], target.ColumnName) {
			missing = true
			continue
		}
		raw, _ := json.Marshal(resolved[i])
		sum := sha256.Sum256(raw)
		fingerprints[i] = hex.EncodeToString(sum[:])
	}
	if missing {
		if item.Kind == "E" {
			return fingerprints, "stale", nil
		}
		return nil, "", errors.New("one or more target objects or columns do not exist in the current schema")
	}
	if item.Kind == "D" {
		if len(item.Targets) < 2 {
			return nil, "", errors.New("relationship knowledge requires two target objects")
		}
		payload := item.Payload
		keys, _ := payload["join_keys"].([]any)
		if len(keys) == 0 {
			return nil, "", errors.New("relationship knowledge requires join keys")
		}
		type joinPair struct{ source, target string }
		declaredPairs := make(map[joinPair]struct{}, len(keys))
		sourceIdx, targetIdx := 0, 1
		for i, t := range item.Targets {
			if t.Role == "source" {
				sourceIdx = i
			}
			if t.Role == "target" {
				targetIdx = i
			}
		}
		for _, raw := range keys {
			key, ok := raw.(map[string]any)
			if !ok {
				return nil, "", errors.New("invalid relationship join key")
			}
			source, _ := key["source_column"].(string)
			target, _ := key["target_column"].(string)
			if !hasColumn(resolved[sourceIdx], source) || !hasColumn(resolved[targetIdx], target) {
				return nil, "", errors.New("relationship join key does not exist on its declared endpoint")
			}
			pair := joinPair{source: source, target: target}
			if _, exists := declaredPairs[pair]; exists {
				return nil, "", errors.New("relationship contains a duplicate join key")
			}
			declaredPairs[pair] = struct{}{}
		}
		origin, _ := payload["origin"].(string)
		if origin == "physical" {
			fkName, _ := payload["physical_fk_name"].(string)
			physicalPairs := make(map[joinPair]struct{})
			for _, fk := range resolved[sourceIdx].ForeignKeys {
				if fk.Name == fkName && strings.EqualFold(fk.ReferencedTable, resolved[targetIdx].Name) {
					physicalPairs[joinPair{source: fk.ColumnName, target: fk.ReferencedColumn}] = struct{}{}
				}
			}
			matches := len(physicalPairs) > 0 && len(physicalPairs) == len(declaredPairs)
			if matches {
				for pair := range physicalPairs {
					if _, exists := declaredPairs[pair]; !exists {
						matches = false
						break
					}
				}
			}
			if !matches {
				return nil, "", errors.New("physical relationship does not match an introspected foreign key")
			}
		}
	}
	return fingerprints, "current", nil
}

func hasColumn(table *model.TableSchema, name string) bool {
	for _, column := range table.Columns {
		if column.Name == name {
			return true
		}
	}
	return false
}

func recordHasTarget(record knowledge.Record, object string) bool {
	for _, target := range record.Targets {
		if target.ObjectName == object || target.SchemaName+"."+target.ObjectName == object {
			return true
		}
	}
	return false
}

func exchangeHash(item knowledge.ExchangeItem) (string, error) {
	b, err := json.Marshal(item)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func changedKnowledgeFields(old, next knowledge.ExchangeItem) []string {
	changed := make([]string, 0)
	if old.Key != next.Key {
		changed = append(changed, "key")
	}
	if old.Kind != next.Kind {
		changed = append(changed, "kind")
	}
	if old.Locale != next.Locale {
		changed = append(changed, "locale")
	}
	if old.Title != next.Title {
		changed = append(changed, "title")
	}
	if old.Description != next.Description {
		changed = append(changed, "description")
	}
	if !jsonEquivalent(old.Aliases, next.Aliases) {
		changed = append(changed, "aliases")
	}
	if !jsonEquivalent(old.Targets, next.Targets) {
		changed = append(changed, "targets")
	}
	if old.Sensitivity != next.Sensitivity {
		changed = append(changed, "sensitivity")
	}
	if old.Source != next.Source {
		changed = append(changed, "source")
	}
	if old.PayloadSchemaVersion != next.PayloadSchemaVersion {
		changed = append(changed, "payload_schema_version")
	}
	if !jsonEquivalent(old.ValidFrom, next.ValidFrom) {
		changed = append(changed, "valid_from")
	}
	if !jsonEquivalent(old.ValidTo, next.ValidTo) {
		changed = append(changed, "valid_to")
	}
	if !jsonEquivalent(old.Payload, next.Payload) {
		changed = append(changed, "payload")
	}
	return changed
}

func jsonEquivalent(a, b any) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}

func newKnowledgeToken() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func queryInt64(r *http.Request, key string) int64 {
	n, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return n
}
