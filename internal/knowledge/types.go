package knowledge

import "time"

const (
	Format              = "faucet.business-knowledge"
	SchemaVersion       = "1.0.0"
	MaxImportBytes      = 32 << 20
	MaxItemsPerImport   = 10_000
	MaxKnowledgeBytes   = 32 << 10
	MaxKnowledgeTargets = 20
	MaxSearchCandidates = 100_000
)

type ExchangeFile struct {
	Format        string          `json:"format"`
	SchemaVersion string          `json:"schema_version"`
	ExportedAt    string          `json:"exported_at"`
	Service       ServiceIdentity `json:"service"`
	Items         []ExchangeItem  `json:"items"`
}

type ServiceIdentity struct {
	Name                string `json:"name"`
	Driver              string `json:"driver"`
	SchemaName          string `json:"schema_name"`
	DatabaseFingerprint string `json:"database_fingerprint,omitempty"`
}

// ExchangeItem intentionally contains no review status, reviewer, timestamp,
// local IDs, or internal revision. Those fields can only be set by Faucet.
type ExchangeItem struct {
	Key                  string         `json:"key"`
	Kind                 string         `json:"kind"`
	Locale               string         `json:"locale"`
	Title                string         `json:"title"`
	Description          string         `json:"description"`
	Aliases              []string       `json:"aliases,omitempty"`
	Targets              []Target       `json:"targets"`
	Sensitivity          string         `json:"sensitivity"`
	Source               Source         `json:"source"`
	PayloadSchemaVersion string         `json:"payload_schema_version"`
	ValidFrom            *time.Time     `json:"valid_from,omitempty"`
	ValidTo              *time.Time     `json:"valid_to,omitempty"`
	Payload              map[string]any `json:"payload"`
	AdminOnly            bool           `json:"-"`
}

type Target struct {
	SchemaName  string `json:"schema_name" db:"schema_name"`
	ObjectType  string `json:"object_type" db:"object_type"`
	ObjectName  string `json:"object_name" db:"object_name"`
	ColumnName  string `json:"column_name,omitempty" db:"column_name"`
	Role        string `json:"role" db:"role"`
	Fingerprint string `json:"-" db:"fingerprint"`
}

type Source struct {
	Type      string `json:"type"`
	Label     string `json:"label,omitempty"`
	Reference string `json:"reference,omitempty"`
}

type Record struct {
	ID                int64      `json:"id"`
	ServiceID         int64      `json:"service_id"`
	Revision          int64      `json:"revision"`
	ReviewStatus      string     `json:"review_status"`
	ReviewerType      string     `json:"reviewer_type,omitempty"`
	ReviewerAdminID   *int64     `json:"reviewer_admin_id,omitempty"`
	ReviewerAPIKeyID  *int64     `json:"reviewer_api_key_id,omitempty"`
	ReviewerRoleID    *int64     `json:"reviewer_role_id,omitempty"`
	ReviewedAt        *time.Time `json:"reviewed_at,omitempty"`
	ReviewNote        string     `json:"review_note,omitempty"`
	State             string     `json:"state"`
	Exposure          string     `json:"exposure"`
	SchemaFingerprint string     `json:"schema_fingerprint,omitempty"`
	ContentSHA256     string     `json:"content_sha256"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
	ExchangeItem
}

type ValidationIssue struct {
	Pointer string `json:"pointer"`
	Message string `json:"message"`
}

type ImportPreviewItem struct {
	Key                 string               `json:"key"`
	Kind                string               `json:"kind"`
	Title               string               `json:"title"`
	Action              string               `json:"action"`
	Sensitivity         string               `json:"sensitivity"`
	ExistingSensitivity string               `json:"existing_sensitivity,omitempty"`
	Targets             []Target             `json:"targets"`
	ChangedFields       []string             `json:"changed_fields,omitempty"`
	DuplicateCandidates []DuplicateCandidate `json:"duplicate_candidates,omitempty"`
	ExistingID          int64                `json:"existing_id,omitempty"`
	ExpectedRevision    int64                `json:"expected_revision,omitempty"`
	Reason              string               `json:"reason,omitempty"`
}

// DuplicateCandidate identifies a knowledge record with identical content
// after excluding the user-assigned natural key. Candidates are advisory;
// Faucet never merges or deletes records automatically.
type DuplicateCandidate struct {
	ID    int64  `json:"id,omitempty"`
	Key   string `json:"key"`
	State string `json:"state,omitempty"`
}

type PlanItem struct {
	Item                ExchangeItem   `json:"item"`
	Action              string         `json:"action"`
	ExistingID          int64          `json:"existing_id,omitempty"`
	ExpectedRevision    int64          `json:"expected_revision,omitempty"`
	ExistingHash        string         `json:"existing_hash,omitempty"`
	PreviousKind        string         `json:"previous_kind,omitempty"`
	PreviousTargets     []Target       `json:"previous_targets,omitempty"`
	PreviousSensitivity string         `json:"previous_sensitivity,omitempty"`
	PreviousAdminOnly   bool           `json:"previous_admin_only,omitempty"`
	Fingerprints        map[int]string `json:"fingerprints,omitempty"`
	State               string         `json:"state,omitempty"`
}

type ImportPlan struct {
	Items []PlanItem `json:"items"`
}

type ReviewScope struct {
	IDs               []int64          `json:"ids,omitempty"`
	Kind              string           `json:"kind,omitempty"`
	State             string           `json:"state,omitempty"`
	ReviewStatus      string           `json:"review_status,omitempty"`
	TargetObject      string           `json:"target_object,omitempty"`
	ExpectedRevisions map[string]int64 `json:"expected_revisions,omitempty"`
}

type ReviewPlan struct {
	Action    string           `json:"action"` // approve or revoke
	IDs       []int64          `json:"ids"`
	Revisions map[string]int64 `json:"revisions"`
	Items     []ReviewPlanItem `json:"items,omitempty"`
}

type ReviewPlanItem struct {
	ID          int64    `json:"id"`
	Kind        string   `json:"kind"`
	Targets     []Target `json:"targets"`
	Sensitivity string   `json:"sensitivity"`
	AdminOnly   bool     `json:"admin_only,omitempty"`
}

type ListFilter struct {
	Kind         string
	State        string
	ReviewStatus string
	Locale       string
	Target       string
	Query        string
	Limit        int
	Offset       int
}
