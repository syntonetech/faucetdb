package mcp

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

type queryResultStats struct {
	OmittedFields   []string `json:"omitted_fields,omitempty"`
	TruncatedFields []string `json:"truncated_fields,omitempty"`
	Bytes           int      `json:"returned_bytes"`
	Truncated       bool     `json:"truncated"`
	Reason          string   `json:"truncation_reason,omitempty"`
}

func scanMCPRow(rows *sqlx.Rows) (map[string]interface{}, []string, []string, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, nil, err
	}
	types, err := rows.ColumnTypes()
	if err != nil {
		return nil, nil, nil, err
	}
	row := make(map[string]interface{}, len(cols))
	if err := rows.MapScan(row); err != nil {
		return nil, nil, nil, err
	}

	typeByName := make(map[string]string, len(types))
	for i, c := range cols {
		if i < len(types) {
			typeByName[c] = strings.ToLower(types[i].DatabaseTypeName())
		}
	}
	return normalizeMCPRow(row, typeByName)
}
func normalizeMCPRow(row map[string]interface{}, typeByName map[string]string) (map[string]interface{}, []string, []string, error) {
	omitted, truncated := map[string]bool{}, map[string]bool{}
	for name, value := range row {
		dbtype := typeByName[name]
		if value == nil {
			continue
		}
		switch v := value.(type) {
		case int64:
			row[name] = fmt.Sprintf("%d", v)
		case time.Time:
			if strings.Contains(dbtype, "offset") || strings.Contains(dbtype, "timestamptz") || strings.Contains(dbtype, "with time zone") {
				row[name] = v.Format(time.RFC3339Nano)
			} else if dbtype == "date" {
				row[name] = v.Format("2006-01-02")
			} else {
				row[name] = v.Format("2006-01-02T15:04:05.999999999")
			}
		case []byte:
			if isBinaryDBType(dbtype) {
				row[name] = map[string]interface{}{"binary_omitted": true, "byte_length": len(v), "database_type": dbtype}
				omitted[name] = true
				continue
			}
			if (dbtype == "xml" || dbtype == "json" || dbtype == "jsonb") && len(v) > mcpFieldBudgetBytes {
				delete(row, name)
				omitted[name] = true
				continue
			}
			if dbtype == "json" || dbtype == "jsonb" {
				if json.Valid(v) {
					row[name] = rawValue(v)
				} else {
					row[name] = string(v)
				}
				continue
			}
			if isDecimalDBType(dbtype) {
				row[name] = string(v)
				continue
			}
			text := string(v)
			if out, cut := truncateUTF8(text, mcpFieldBudgetBytes); cut {
				row[name] = out
				truncated[name] = true
			} else {
				row[name] = text
			}
		case string:
			if (dbtype == "xml" || dbtype == "json" || dbtype == "jsonb") && len(v) > mcpFieldBudgetBytes {
				delete(row, name)
				omitted[name] = true
				continue
			}
			if out, cut := truncateUTF8(v, mcpFieldBudgetBytes); cut {
				row[name] = out
				truncated[name] = true
			}
		}
	}
	return row, sortedKeys(omitted), sortedKeys(truncated), nil
}

func rawValue(b []byte) interface{} {
	var v interface{}
	if json.Unmarshal(b, &v) == nil {
		return v
	}
	return string(b)
}
func isDecimalDBType(t string) bool {
	return t == "decimal" || t == "numeric" || t == "money" || t == "smallmoney"
}
func isBinaryDBType(t string) bool {
	return strings.Contains(t, "binary") || t == "image" || t == "bytea" || t == "blob" || t == "mediumblob" || t == "longblob" || t == "bfile"
}

func appendBudgetedRow(records []map[string]interface{}, row map[string]interface{}, stats *queryResultStats) bool {
	_ = records
	b, err := json.Marshal(row)
	if err != nil {
		return false
	}
	if stats.Bytes+len(b) > mcpToolPayloadBudgetBytes-2048 {
		stats.Truncated = true
		stats.Reason = "response_byte_budget"
		return false
	}
	stats.Bytes += len(b)
	return true
}

func sortedKeys(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
