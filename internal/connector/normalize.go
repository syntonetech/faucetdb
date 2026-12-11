package connector

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// NormalizeScannedRow applies database-column semantics before JSON encoding.
// Exact numerics and int64 values become strings; unzoned timestamps stay
// wall-clock strings instead of acquiring a synthetic UTC suffix.
func NormalizeScannedRow(rows *sqlx.Rows, row map[string]interface{}) {
	columns, err := rows.Columns()
	if err != nil {
		return
	}
	types, err := rows.ColumnTypes()
	if err != nil {
		return
	}
	dbTypes := make(map[string]string, len(columns))
	for i, name := range columns {
		if i < len(types) {
			dbTypes[name] = strings.ToLower(types[i].DatabaseTypeName())
		}
	}
	for name, value := range row {
		t := dbTypes[name]
		switch v := value.(type) {
		case int64:
			row[name] = fmt.Sprintf("%d", v)
		case []byte:
			if t == "json" || t == "jsonb" {
				var raw interface{}
				if json.Unmarshal(v, &raw) == nil {
					row[name] = raw
				} else {
					row[name] = string(v)
				}
			} else {
				row[name] = string(v)
			}
		case time.Time:
			if strings.Contains(t, "offset") || strings.Contains(t, "timestamptz") || strings.Contains(t, "with time zone") {
				row[name] = v.Format(time.RFC3339Nano)
			} else if t == "date" {
				row[name] = v.Format("2006-01-02")
			} else {
				row[name] = v.Format("2006-01-02T15:04:05.999999999")
			}
		}
	}
}

func isExactNumeric(t string) bool {
	return t == "decimal" || t == "numeric" || t == "money" || t == "smallmoney"
}
