package config

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/faucetdb/faucet/internal/knowledge"
)

var ErrKnowledgeConflict = errors.New("knowledge revision conflict")

type knowledgeRow struct {
	ID                int64         `db:"id"`
	ServiceID         int64         `db:"service_id"`
	NaturalKey        string        `db:"natural_key"`
	Kind              string        `db:"kind"`
	Locale            string        `db:"locale"`
	Title             string        `db:"title"`
	Description       string        `db:"description"`
	AliasesJSON       string        `db:"aliases_json"`
	Sensitivity       string        `db:"sensitivity"`
	SourceJSON        string        `db:"source_json"`
	PayloadVersion    string        `db:"payload_schema_version"`
	PayloadJSON       string        `db:"payload_json"`
	SearchText        string        `db:"search_text"`
	ReviewStatus      string        `db:"review_status"`
	ReviewerAdminID   sql.NullInt64 `db:"reviewer_admin_id"`
	ReviewedAt        sql.NullTime  `db:"reviewed_at"`
	ReviewNote        string        `db:"review_note"`
	State             string        `db:"state"`
	Exposure          string        `db:"exposure"`
	ValidFrom         sql.NullTime  `db:"valid_from"`
	ValidTo           sql.NullTime  `db:"valid_to"`
	SchemaFingerprint string        `db:"schema_fingerprint"`
	Revision          int64         `db:"revision"`
	ContentSHA256     string        `db:"content_sha256"`
	DuplicateSHA256   string        `db:"duplicate_sha256"`
	CreatedAt         time.Time     `db:"created_at"`
	UpdatedAt         time.Time     `db:"updated_at"`
}

func (s *Store) GetKnowledge(ctx context.Context, serviceID, id int64) (*knowledge.Record, error) {
	var row knowledgeRow
	if err := s.db.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s.recordFromRow(ctx, &row, s.db)
}

func (s *Store) GetKnowledgeByKey(ctx context.Context, serviceID int64, key, locale string) (*knowledge.Record, error) {
	var row knowledgeRow
	if err := s.db.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND natural_key=? AND locale=?`, serviceID, key, locale); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s.recordFromRow(ctx, &row, s.db)
}

// FindKnowledgeDuplicates returns exact key-independent content matches for an
// import preview. The lookup is indexed and scans all matching records, while
// the caller decides whether to keep separate records or resolve the candidate.
func (s *Store) FindKnowledgeDuplicates(ctx context.Context, serviceID int64, items []knowledge.ExchangeItem) (map[string][]knowledge.DuplicateCandidate, error) {
	fingerprints := make(map[string]struct{}, len(items))
	for _, item := range items {
		fingerprint, err := knowledge.DuplicateFingerprint(item)
		if err != nil {
			return nil, err
		}
		fingerprints[fingerprint] = struct{}{}
	}
	result := make(map[string][]knowledge.DuplicateCandidate, len(fingerprints))
	values := make([]string, 0, len(fingerprints))
	for fingerprint := range fingerprints {
		values = append(values, fingerprint)
	}
	for start := 0; start < len(values); start += 500 {
		end := min(start+500, len(values))
		marks := strings.TrimRight(strings.Repeat("?,", end-start), ",")
		args := make([]any, 0, end-start+1)
		args = append(args, serviceID)
		for _, fingerprint := range values[start:end] {
			args = append(args, fingerprint)
		}
		var rows []struct {
			ID              int64  `db:"id"`
			NaturalKey      string `db:"natural_key"`
			State           string `db:"state"`
			DuplicateSHA256 string `db:"duplicate_sha256"`
		}
		query := `SELECT id,natural_key,state,duplicate_sha256 FROM business_knowledge WHERE service_id=? AND duplicate_sha256 IN (` + marks + `) ORDER BY id`
		if err := s.db.SelectContext(ctx, &rows, query, args...); err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.DuplicateSHA256] = append(result[row.DuplicateSHA256], knowledge.DuplicateCandidate{ID: row.ID, Key: row.NaturalKey, State: row.State})
		}
	}
	return result, nil
}

func (s *Store) ListKnowledge(ctx context.Context, serviceID int64, f knowledge.ListFilter) ([]knowledge.Record, int, error) {
	where := []string{"service_id = ?"}
	args := []any{serviceID}
	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.State != "" {
		where = append(where, "state = ?")
		args = append(args, f.State)
	}
	if f.ReviewStatus != "" {
		where = append(where, "review_status = ?")
		args = append(args, f.ReviewStatus)
	}
	if f.Locale != "" {
		where = append(where, "locale = ?")
		args = append(args, f.Locale)
	}
	if f.Query != "" {
		where = append(where, "search_text LIKE ? ESCAPE '\\'")
		q := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(strings.ToLower(f.Query))
		args = append(args, "%"+q+"%")
	}
	if f.Target != "" {
		where = append(where, `EXISTS (SELECT 1 FROM business_knowledge_targets t WHERE t.knowledge_id=business_knowledge.id AND (t.object_name=? OR t.object_name LIKE ? ESCAPE '\\'))`)
		q := strings.NewReplacer("\\", "\\\\", "%", "\\%", "_", "\\_").Replace(f.Target)
		args = append(args, f.Target, "%"+q+"%")
	}
	filterSQL := strings.Join(where, " AND ")
	var total int
	if err := s.db.GetContext(ctx, &total, `SELECT COUNT(*) FROM business_knowledge WHERE `+filterSQL, args...); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 {
		f.Limit = 50
	} else if f.Limit > knowledge.MaxSearchCandidates {
		f.Limit = knowledge.MaxSearchCandidates
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	var rows []knowledgeRow
	if err := s.db.SelectContext(ctx, &rows, `SELECT * FROM business_knowledge WHERE `+filterSQL+` ORDER BY kind, natural_key, locale, id LIMIT ? OFFSET ?`, pageArgs...); err != nil {
		return nil, 0, err
	}
	out, err := s.recordsFromRows(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// ListKnowledgeForTarget returns only knowledge explicitly linked to one
// object. MCP catalog tools call this once per returned object, so avoid
// loading and filtering the service's entire knowledge catalog each time.
func (s *Store) ListKnowledgeForTarget(ctx context.Context, serviceID int64, object string, limit int) ([]knowledge.Record, error) {
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	var rows []knowledgeRow
	query := `SELECT DISTINCT k.* FROM business_knowledge k
		JOIN business_knowledge_targets t ON t.knowledge_id=k.id
		WHERE k.service_id=? AND k.state='current' AND k.review_status='verified' AND t.object_name=?
		ORDER BY k.kind, k.natural_key, k.locale, k.id LIMIT ?`
	if err := s.db.SelectContext(ctx, &rows, query, serviceID, object, limit); err != nil {
		return nil, err
	}
	return s.recordsFromRows(ctx, rows)
}

func (s *Store) recordFromRow(ctx context.Context, row *knowledgeRow, q sqlx.ExtContext) (*knowledge.Record, error) {
	var targets []knowledge.Target
	if err := sqlx.SelectContext(ctx, q, &targets, `SELECT schema_name, object_type, object_name, column_name, target_role AS role, fingerprint FROM business_knowledge_targets WHERE knowledge_id=? ORDER BY ordinal`, row.ID); err != nil {
		return nil, err
	}
	return knowledgeRecordFromRow(row, targets)
}

type knowledgeTargetRow struct {
	KnowledgeID int64  `db:"knowledge_id"`
	SchemaName  string `db:"schema_name"`
	ObjectType  string `db:"object_type"`
	ObjectName  string `db:"object_name"`
	ColumnName  string `db:"column_name"`
	Role        string `db:"role"`
	Fingerprint string `db:"fingerprint"`
}

func (s *Store) recordsFromRows(ctx context.Context, rows []knowledgeRow) ([]knowledge.Record, error) {
	if len(rows) == 0 {
		return []knowledge.Record{}, nil
	}
	targetsByID := make(map[int64][]knowledge.Target, len(rows))
	for start := 0; start < len(rows); start += 500 {
		end := min(start+500, len(rows))
		marks := strings.TrimRight(strings.Repeat("?,", end-start), ",")
		args := make([]any, 0, end-start)
		for _, row := range rows[start:end] {
			args = append(args, row.ID)
		}
		var targetRows []knowledgeTargetRow
		query := `SELECT knowledge_id,schema_name,object_type,object_name,column_name,target_role AS role,fingerprint FROM business_knowledge_targets WHERE knowledge_id IN (` + marks + `) ORDER BY knowledge_id,ordinal`
		if err := s.db.SelectContext(ctx, &targetRows, query, args...); err != nil {
			return nil, err
		}
		for _, target := range targetRows {
			targetsByID[target.KnowledgeID] = append(targetsByID[target.KnowledgeID], knowledge.Target{SchemaName: target.SchemaName, ObjectType: target.ObjectType, ObjectName: target.ObjectName, ColumnName: target.ColumnName, Role: target.Role, Fingerprint: target.Fingerprint})
		}
	}
	out := make([]knowledge.Record, 0, len(rows))
	for i := range rows {
		record, err := knowledgeRecordFromRow(&rows[i], targetsByID[rows[i].ID])
		if err != nil {
			return nil, err
		}
		out = append(out, *record)
	}
	return out, nil
}

func knowledgeRecordFromRow(row *knowledgeRow, targets []knowledge.Target) (*knowledge.Record, error) {
	var aliases []string
	var source knowledge.Source
	var payload map[string]any
	if err := json.Unmarshal([]byte(row.AliasesJSON), &aliases); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(row.SourceJSON), &source); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(row.PayloadJSON), &payload); err != nil {
		return nil, err
	}
	if targets == nil {
		targets = []knowledge.Target{}
	}
	item := knowledge.ExchangeItem{
		Key: row.NaturalKey, Kind: row.Kind, Locale: row.Locale, Title: row.Title,
		Description: row.Description, Aliases: aliases, Targets: targets,
		Sensitivity: row.Sensitivity, Source: source, PayloadSchemaVersion: row.PayloadVersion,
		Payload: payload,
	}
	if row.ValidFrom.Valid {
		t := row.ValidFrom.Time
		item.ValidFrom = &t
	}
	if row.ValidTo.Valid {
		t := row.ValidTo.Time
		item.ValidTo = &t
	}
	record := &knowledge.Record{
		ID: row.ID, ServiceID: row.ServiceID, Revision: row.Revision, ReviewStatus: row.ReviewStatus,
		ReviewNote: row.ReviewNote, State: row.State, Exposure: row.Exposure,
		SchemaFingerprint: row.SchemaFingerprint, ContentSHA256: row.ContentSHA256,
		CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ExchangeItem: item,
	}
	if row.ReviewerAdminID.Valid {
		id := row.ReviewerAdminID.Int64
		record.ReviewerAdminID = &id
	}
	if row.ReviewedAt.Valid {
		t := row.ReviewedAt.Time
		record.ReviewedAt = &t
	}
	return record, nil
}

func (s *Store) CreateKnowledge(ctx context.Context, serviceID int64, item knowledge.ExchangeItem, fingerprints map[int]string, actorID int64, approve bool, reviewNote, state string) (*knowledge.Record, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	record, err := insertKnowledgeTx(ctx, tx, serviceID, item, fingerprints, actorID, approve, reviewNote, state)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetKnowledge(ctx, serviceID, record.ID)
}

func (s *Store) UpdateKnowledge(ctx context.Context, serviceID, id, revision int64, item knowledge.ExchangeItem, fingerprints map[int]string, actorID int64, approve bool, reviewNote, state string) (*knowledge.Record, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var old knowledgeRow
	if err := tx.GetContext(ctx, &old, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if old.Revision != revision {
		return nil, ErrKnowledgeConflict
	}
	oldRecord, err := s.recordFromRow(ctx, &old, tx)
	if err != nil {
		return nil, err
	}
	status, reviewer, reviewed := reviewFields(actorID, approve)
	if state == "" {
		state = "current"
	}
	if state == "stale" {
		item.AdminOnly = true
	}
	searchText := buildSearchText(item)
	hash, err := hashItem(item)
	if err != nil {
		return nil, err
	}
	aliases, _ := json.Marshal(item.Aliases)
	source, _ := json.Marshal(item.Source)
	payload, _ := json.Marshal(item.Payload)
	schemaFP := combinedFingerprint(fingerprints)
	exposure := exposureFor(item)
	duplicateHash, err := knowledge.DuplicateFingerprint(item)
	if err != nil {
		return nil, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE business_knowledge SET natural_key=?, kind=?, locale=?, title=?, description=?, aliases_json=?, sensitivity=?, source_json=?, payload_schema_version=?, payload_json=?, search_text=?, review_status=?, reviewer_admin_id=?, reviewed_at=?, review_note=?, state=?, exposure=?, valid_from=?, valid_to=?, schema_fingerprint=?, revision=revision+1, content_sha256=?, duplicate_sha256=?, updated_at=CURRENT_TIMESTAMP WHERE service_id=? AND id=? AND revision=?`,
		item.Key, item.Kind, item.Locale, item.Title, item.Description, string(aliases), item.Sensitivity, string(source), item.PayloadSchemaVersion, string(payload), searchText, status, reviewer, reviewed, reviewNote, state, exposure, item.ValidFrom, item.ValidTo, schemaFP, hash, duplicateHash, serviceID, id, revision)
	if err != nil {
		return nil, err
	}
	changed, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if changed != 1 {
		return nil, ErrKnowledgeConflict
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM business_knowledge_targets WHERE knowledge_id=?`, id); err != nil {
		return nil, err
	}
	if err := insertTargetsTx(ctx, tx, id, item.Targets, fingerprints); err != nil {
		return nil, err
	}
	if err := auditKnowledgeTx(ctx, tx, serviceID, id, actorID, "update", item.Key, old.Revision, old.Revision+1, old.ContentSHA256, hash, map[string]any{"targets": len(item.Targets), "approved": approve}); err != nil {
		return nil, err
	}
	_ = oldRecord
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetKnowledge(ctx, serviceID, id)
}

func insertKnowledgeTx(ctx context.Context, tx *sqlx.Tx, serviceID int64, item knowledge.ExchangeItem, fingerprints map[int]string, actorID int64, approve bool, reviewNote, state string) (*knowledge.Record, error) {
	status, reviewer, reviewed := reviewFields(actorID, approve)
	if state == "" {
		state = "current"
	}
	if state == "stale" {
		item.AdminOnly = true
	}
	aliases, err := json.Marshal(item.Aliases)
	if err != nil {
		return nil, err
	}
	source, err := json.Marshal(item.Source)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(item.Payload)
	if err != nil {
		return nil, err
	}
	hash, err := hashItem(item)
	if err != nil {
		return nil, err
	}
	duplicateHash, err := knowledge.DuplicateFingerprint(item)
	if err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO business_knowledge(service_id,natural_key,kind,locale,title,description,aliases_json,sensitivity,source_json,payload_schema_version,payload_json,search_text,review_status,reviewer_admin_id,reviewed_at,review_note,state,exposure,valid_from,valid_to,schema_fingerprint,revision,content_sha256,duplicate_sha256) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)`,
		serviceID, item.Key, item.Kind, item.Locale, item.Title, item.Description, string(aliases), item.Sensitivity, string(source), item.PayloadSchemaVersion, string(payload), buildSearchText(item), status, reviewer, reviewed, reviewNote, state, exposureFor(item), item.ValidFrom, item.ValidTo, combinedFingerprint(fingerprints), hash, duplicateHash)
	if err != nil {
		return nil, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return nil, err
	}
	if err := insertTargetsTx(ctx, tx, id, item.Targets, fingerprints); err != nil {
		return nil, err
	}
	if err := auditKnowledgeTx(ctx, tx, serviceID, id, actorID, "create", item.Key, 0, 1, "", hash, map[string]any{"targets": len(item.Targets), "approved": approve}); err != nil {
		return nil, err
	}
	return &knowledge.Record{ID: id}, nil
}

func insertTargetsTx(ctx context.Context, tx *sqlx.Tx, id int64, targets []knowledge.Target, fingerprints map[int]string) error {
	for i, target := range targets {
		fp := fingerprints[i]
		if _, err := tx.ExecContext(ctx, `INSERT INTO business_knowledge_targets(knowledge_id,ordinal,schema_name,object_type,object_name,column_name,target_role,fingerprint) VALUES(?,?,?,?,?,?,?,?)`, id, i, target.SchemaName, target.ObjectType, target.ObjectName, target.ColumnName, target.Role, fp); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) DeleteKnowledge(ctx context.Context, serviceID, id, revision, actorID int64) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row knowledgeRow
	if err := tx.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if row.Revision != revision {
		return ErrKnowledgeConflict
	}
	res, err := tx.ExecContext(ctx, `UPDATE business_knowledge SET state='retired',review_status='revoked',reviewer_admin_id=?,reviewed_at=CURRENT_TIMESTAMP,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE service_id=? AND id=? AND revision=?`, actorID, serviceID, id, revision)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed != 1 {
		return ErrKnowledgeConflict
	}
	if err := auditKnowledgeTx(ctx, tx, serviceID, id, actorID, "delete", row.NaturalKey, revision, revision+1, row.ContentSHA256, row.ContentSHA256, nil); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) ReviewKnowledge(ctx context.Context, serviceID, actorID int64, plan knowledge.ReviewPlan) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range plan.IDs {
		expected, ok := plan.Revisions[fmt.Sprint(id)]
		if !ok {
			return ErrKnowledgeConflict
		}
		var row knowledgeRow
		if err := tx.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if row.Revision != expected {
			return ErrKnowledgeConflict
		}
		status := "verified"
		operation := "approve"
		var reviewer any = actorID
		var reviewed any = time.Now().UTC()
		if plan.Action == "revoke" {
			status = "revoked"
			operation = "revoke"
		}
		res, err := tx.ExecContext(ctx, `UPDATE business_knowledge SET review_status=?,reviewer_admin_id=?,reviewed_at=?,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE service_id=? AND id=? AND revision=?`, status, reviewer, reviewed, serviceID, id, expected)
		if err != nil {
			return err
		}
		changed, _ := res.RowsAffected()
		if changed != 1 {
			return ErrKnowledgeConflict
		}
		if err := auditKnowledgeTx(ctx, tx, serviceID, id, actorID, operation, row.NaturalKey, expected, expected+1, row.ContentSHA256, row.ContentSHA256, nil); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) PutKnowledgePlan(ctx context.Context, token string, serviceID, actorID int64, planType, fileSHA string, plan any, ttl time.Duration) error {
	data, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	if _, err = s.db.ExecContext(ctx, `DELETE FROM business_knowledge_plans WHERE expires_at<=CURRENT_TIMESTAMP OR used_at IS NOT NULL`); err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO business_knowledge_plans(plan_token,service_id,actor_admin_id,plan_type,file_sha256,plan_json,expires_at) VALUES(?,?,?,?,?,?,?)`, hashPlanToken(token), serviceID, actorID, planType, fileSHA, string(data), time.Now().UTC().Add(ttl))
	return err
}

func (s *Store) GetKnowledgePlan(ctx context.Context, token string, serviceID, actorID int64, planType string, into any) (string, error) {
	var row struct {
		FileSHA  string `db:"file_sha256"`
		PlanJSON string `db:"plan_json"`
	}
	err := s.db.GetContext(ctx, &row, `SELECT file_sha256,plan_json FROM business_knowledge_plans WHERE plan_token=? AND service_id=? AND actor_admin_id=? AND plan_type=? AND used_at IS NULL AND expires_at>CURRENT_TIMESTAMP`, hashPlanToken(token), serviceID, actorID, planType)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	if err := json.Unmarshal([]byte(row.PlanJSON), into); err != nil {
		return "", err
	}
	return row.FileSHA, nil
}

func (s *Store) ConsumeKnowledgePlan(ctx context.Context, token string, serviceID, actorID int64, planType string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE business_knowledge_plans SET used_at=CURRENT_TIMESTAMP WHERE plan_token=? AND service_id=? AND actor_admin_id=? AND plan_type=? AND used_at IS NULL AND expires_at>CURRENT_TIMESTAMP`, hashPlanToken(token), serviceID, actorID, planType)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed != 1 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ApplyKnowledgeImport(ctx context.Context, token string, serviceID, actorID int64, plan knowledge.ImportPlan, approve bool, reviewNote string) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tokenHash := hashPlanToken(token)
	var available int
	if err := tx.GetContext(ctx, &available, `SELECT 1 FROM business_knowledge_plans WHERE plan_token=? AND service_id=? AND actor_admin_id=? AND plan_type='import' AND used_at IS NULL AND expires_at>CURRENT_TIMESTAMP`, tokenHash, serviceID, actorID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	for _, entry := range plan.Items {
		var existing knowledgeRow
		err := tx.GetContext(ctx, &existing, `SELECT * FROM business_knowledge WHERE service_id=? AND natural_key=? AND locale=?`, serviceID, entry.Item.Key, entry.Item.Locale)
		if entry.Action == "create" {
			if err == nil {
				return ErrKnowledgeConflict
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			continue
		}
		if errors.Is(err, sql.ErrNoRows) {
			return ErrKnowledgeConflict
		}
		if err != nil {
			return err
		}
		if existing.ID != entry.ExistingID || existing.Revision != entry.ExpectedRevision || existing.ContentSHA256 != entry.ExistingHash {
			return ErrKnowledgeConflict
		}
	}
	for _, entry := range plan.Items {
		switch entry.Action {
		case "create":
			if _, err := insertKnowledgeTx(ctx, tx, serviceID, entry.Item, entry.Fingerprints, actorID, approve, reviewNote, entry.State); err != nil {
				return err
			}
		case "update":
			if err := updateKnowledgeTx(ctx, tx, serviceID, entry.ExistingID, entry.ExpectedRevision, entry.Item, entry.Fingerprints, actorID, approve, reviewNote, entry.State); err != nil {
				return err
			}
		case "unchanged":
			if approve {
				var row knowledgeRow
				if err := tx.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, entry.ExistingID); err != nil {
					return err
				}
				if row.ReviewStatus != "verified" {
					res, err := tx.ExecContext(ctx, `UPDATE business_knowledge SET review_status='verified',reviewer_admin_id=?,reviewed_at=?,review_note=?,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE service_id=? AND id=? AND revision=?`, actorID, time.Now().UTC(), reviewNote, serviceID, row.ID, entry.ExpectedRevision)
					if err != nil {
						return err
					}
					changed, _ := res.RowsAffected()
					if changed != 1 {
						return ErrKnowledgeConflict
					}
					if err := auditKnowledgeTx(ctx, tx, serviceID, row.ID, actorID, "approve_import", row.NaturalKey, row.Revision, row.Revision+1, row.ContentSHA256, row.ContentSHA256, nil); err != nil {
						return err
					}
				}
			}
		default:
			return fmt.Errorf("unknown import plan action %q", entry.Action)
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM business_knowledge_plans WHERE plan_token=? AND service_id=? AND actor_admin_id=? AND plan_type='import' AND used_at IS NULL AND expires_at>CURRENT_TIMESTAMP`, tokenHash, serviceID, actorID)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

func updateKnowledgeTx(ctx context.Context, tx *sqlx.Tx, serviceID, id, revision int64, item knowledge.ExchangeItem, fingerprints map[int]string, actorID int64, approve bool, reviewNote, state string) error {
	status, reviewer, reviewed := reviewFields(actorID, approve)
	if state == "" {
		state = "current"
	}
	if state == "stale" {
		item.AdminOnly = true
	}
	aliases, err := json.Marshal(item.Aliases)
	if err != nil {
		return err
	}
	source, err := json.Marshal(item.Source)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(item.Payload)
	if err != nil {
		return err
	}
	hash, err := hashItem(item)
	if err != nil {
		return err
	}
	var old knowledgeRow
	if err := tx.GetContext(ctx, &old, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id); err != nil {
		return err
	}
	if old.Revision != revision {
		return ErrKnowledgeConflict
	}
	duplicateHash, err := knowledge.DuplicateFingerprint(item)
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE business_knowledge SET natural_key=?,kind=?,locale=?,title=?,description=?,aliases_json=?,sensitivity=?,source_json=?,payload_schema_version=?,payload_json=?,search_text=?,review_status=?,reviewer_admin_id=?,reviewed_at=?,review_note=?,state=?,exposure=?,valid_from=?,valid_to=?,schema_fingerprint=?,revision=revision+1,content_sha256=?,duplicate_sha256=?,updated_at=CURRENT_TIMESTAMP WHERE service_id=? AND id=? AND revision=?`, item.Key, item.Kind, item.Locale, item.Title, item.Description, string(aliases), item.Sensitivity, string(source), item.PayloadSchemaVersion, string(payload), buildSearchText(item), status, reviewer, reviewed, reviewNote, state, exposureFor(item), item.ValidFrom, item.ValidTo, combinedFingerprint(fingerprints), hash, duplicateHash, serviceID, id, revision)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed != 1 {
		return ErrKnowledgeConflict
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM business_knowledge_targets WHERE knowledge_id=?`, id); err != nil {
		return err
	}
	if err := insertTargetsTx(ctx, tx, id, item.Targets, fingerprints); err != nil {
		return err
	}
	return auditKnowledgeTx(ctx, tx, serviceID, id, actorID, "import_update", item.Key, old.Revision, old.Revision+1, old.ContentSHA256, hash, map[string]any{"targets": len(item.Targets), "approved": approve})
}

func (s *Store) ApplyKnowledgeReview(ctx context.Context, token string, serviceID, actorID int64, plan knowledge.ReviewPlan) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	tokenHash := hashPlanToken(token)
	var available int
	if err := tx.GetContext(ctx, &available, `SELECT 1 FROM business_knowledge_plans WHERE plan_token=? AND service_id=? AND actor_admin_id=? AND plan_type='review' AND used_at IS NULL AND expires_at>CURRENT_TIMESTAMP`, tokenHash, serviceID, actorID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	for _, id := range plan.IDs {
		expected, ok := plan.Revisions[fmt.Sprint(id)]
		if !ok {
			return ErrKnowledgeConflict
		}
		var row knowledgeRow
		if err := tx.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		if row.Revision != expected {
			return ErrKnowledgeConflict
		}
	}
	for _, id := range plan.IDs {
		expected := plan.Revisions[fmt.Sprint(id)]
		var row knowledgeRow
		_ = tx.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id)
		status := "verified"
		operation := "approve"
		var reviewer any = actorID
		var reviewed any = time.Now().UTC()
		if plan.Action == "revoke" {
			status = "revoked"
			operation = "revoke"
		} else if plan.Action != "approve" {
			return errors.New("invalid review action")
		}
		res, err := tx.ExecContext(ctx, `UPDATE business_knowledge SET review_status=?,reviewer_admin_id=?,reviewed_at=?,revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE service_id=? AND id=? AND revision=?`, status, reviewer, reviewed, serviceID, id, expected)
		if err != nil {
			return err
		}
		changed, _ := res.RowsAffected()
		if changed != 1 {
			return ErrKnowledgeConflict
		}
		if err := auditKnowledgeTx(ctx, tx, serviceID, id, actorID, operation, row.NaturalKey, expected, expected+1, row.ContentSHA256, row.ContentSHA256, nil); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM business_knowledge_plans WHERE plan_token=? AND service_id=? AND actor_admin_id=? AND plan_type='review' AND used_at IS NULL AND expires_at>CURRENT_TIMESTAMP`, tokenHash, serviceID, actorID)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}

func (s *Store) AuditKnowledge(ctx context.Context, serviceID, id, actorID int64, operation, key string, oldRevision, newRevision int64, oldHash, newHash string, details any) error {
	data, _ := json.Marshal(details)
	_, err := s.db.ExecContext(ctx, `INSERT INTO business_knowledge_audit(service_id,knowledge_id,actor_admin_id,operation,natural_key,old_revision,new_revision,old_sha256,new_sha256,details_json) VALUES(?,?,?,?,?,?,?,?,?,?)`, serviceID, id, actorID, operation, key, nullableInt(oldRevision), nullableInt(newRevision), oldHash, newHash, string(data))
	return err
}

func (s *Store) MarkKnowledgeStale(ctx context.Context, serviceID, id, revision, actorID int64) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var row knowledgeRow
	if err := tx.GetContext(ctx, &row, `SELECT * FROM business_knowledge WHERE service_id=? AND id=?`, serviceID, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if row.Revision != revision {
		return ErrKnowledgeConflict
	}
	res, err := tx.ExecContext(ctx, `UPDATE business_knowledge SET state='stale',exposure='admin_only',revision=revision+1,updated_at=CURRENT_TIMESTAMP WHERE service_id=? AND id=? AND revision=?`, serviceID, id, revision)
	if err != nil {
		return err
	}
	changed, _ := res.RowsAffected()
	if changed != 1 {
		return ErrKnowledgeConflict
	}
	if err := auditKnowledgeTx(ctx, tx, serviceID, id, actorID, "mark_stale", row.NaturalKey, revision, revision+1, row.ContentSHA256, row.ContentSHA256, nil); err != nil {
		return err
	}
	return tx.Commit()
}

func auditKnowledgeTx(ctx context.Context, tx *sqlx.Tx, serviceID, id, actorID int64, operation, key string, oldRevision, newRevision int64, oldHash, newHash string, details any) error {
	data, _ := json.Marshal(details)
	_, err := tx.ExecContext(ctx, `INSERT INTO business_knowledge_audit(service_id,knowledge_id,actor_admin_id,operation,natural_key,old_revision,new_revision,old_sha256,new_sha256,details_json) VALUES(?,?,?,?,?,?,?,?,?,?)`, serviceID, id, actorID, operation, key, nullableInt(oldRevision), nullableInt(newRevision), oldHash, newHash, string(data))
	return err
}

func reviewFields(actorID int64, approve bool) (string, any, any) {
	if approve {
		return "verified", actorID, time.Now().UTC()
	}
	return "needs_review", nil, nil
}

func exposureFor(item knowledge.ExchangeItem) string {
	if item.AdminOnly || item.Kind == "E" && len(item.Targets) == 0 {
		return "admin_only"
	}
	return "available"
}

func hashItem(item knowledge.ExchangeItem) (string, error) {
	b, err := json.Marshal(item)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

func buildSearchText(item knowledge.ExchangeItem) string {
	copyPayload := map[string]any{}
	for k, v := range item.Payload {
		if k != "sql_text" {
			copyPayload[k] = v
		}
	}
	payload, _ := json.Marshal(copyPayload)
	targets, _ := json.Marshal(item.Targets)
	aliases, _ := json.Marshal(item.Aliases)
	return strings.ToLower(strings.Join([]string{item.Key, item.Kind, item.Locale, item.Title, item.Description, string(aliases), string(targets), string(payload)}, " "))
}

func combinedFingerprint(fingerprints map[int]string) string {
	if len(fingerprints) == 0 {
		return ""
	}
	keys := make([]int, 0, len(fingerprints))
	for k := range fingerprints {
		keys = append(keys, k)
	}
	// Stable index order is sufficient because target order is part of the exchanged record.
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[i] > keys[j] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(fingerprints[k])
		b.WriteByte(0)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func nullableInt(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func hashPlanToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
