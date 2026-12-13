package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/faucetdb/faucet/internal/model"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestTruncateUTF8UsesByteLimitAndKeepsValidText(t *testing.T) {
	input := strings.Repeat("中", 6000)
	got, truncated := truncateUTF8(input, 16384)
	if !truncated || len(got) > 16384 || !strings.HasPrefix(input, got) {
		t.Fatalf("unexpected UTF-8 truncation: bytes=%d truncated=%v", len(got), truncated)
	}
	if !json.Valid([]byte(`"` + got + `"`)) {
		t.Fatal("truncated text is not valid UTF-8 JSON")
	}
}

func TestPageWindowWithSixteenThousandObjects(t *testing.T) {
	const total = 16000
	seen := map[int]bool{}
	for offset := 0; offset < total; {
		start, end, count := pageWindow(total, 500, offset)
		if count != total || start != offset || end <= start || end-start > 500 {
			t.Fatalf("invalid window (%d,%d,%d) at %d", start, end, count, offset)
		}
		for i := start; i < end; i++ {
			if seen[i] {
				t.Fatalf("duplicate object %d", i)
			}
			seen[i] = true
		}
		offset = end
	}
	if len(seen) != total {
		t.Fatalf("covered %d of %d objects", len(seen), total)
	}
	start, end, count := pageWindow(total, 500, 20000)
	if start != total || end != total || count != total {
		t.Fatalf("out-of-range offset produced (%d,%d,%d)", start, end, count)
	}
}

func TestBoundedJSONKeepsValidEnvelopeAndWholeRows(t *testing.T) {
	rows := make([]map[string]interface{}, 80)
	for i := range rows {
		rows[i] = map[string]interface{}{"value": strings.Repeat("中", 6000), "id": i}
	}
	result, err := boundedJSON(map[string]interface{}{"records": rows, "returned_rows": len(rows)})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError {
		t.Fatal("boundedJSON returned an error")
	}
	if len(result.Content) == 0 {
		t.Fatal("missing JSON content")
	}
	tc, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("content type %T is not text", result.Content[0])
	}
	text := tc.Text
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(text), &decoded); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(text) > mcpToolPayloadBudgetBytes {
		t.Fatalf("response is %d bytes", len(text))
	}
	if decoded["truncated"] != true {
		t.Fatal("oversized response did not report truncation")
	}
	if len(decoded["records"].([]interface{})) == len(rows) {
		t.Fatal("expected complete-row pagination truncation")
	}
}

func TestQueryPageStateContinuesAfterResponseBudgetTruncation(t *testing.T) {
	result := map[string]interface{}{}
	addQueryPageState(result, 40, 7, true)
	if result["has_more"] != true || result["next_offset"] != 47 {
		t.Fatalf("unexpected continuation state: %#v", result)
	}
}

func TestBoundedJSONRecalculatesNextOffsetWhenDroppingRows(t *testing.T) {
	rows := make([]map[string]interface{}, 80)
	for i := range rows {
		rows[i] = map[string]interface{}{"value": strings.Repeat("中", 6000), "id": i}
	}
	result, err := boundedJSON(map[string]interface{}{
		"records": rows, "offset": 40, "next_offset": 120, "returned_rows": len(rows),
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || len(result.Content) == 0 {
		t.Fatalf("boundedJSON failed: %#v", result)
	}
	var decoded map[string]interface{}
	if err := json.Unmarshal([]byte(result.Content[0].(mcp.TextContent).Text), &decoded); err != nil {
		t.Fatal(err)
	}
	returned := len(decoded["records"].([]interface{}))
	if decoded["has_more"] != true || decoded["next_offset"] != float64(40+returned) {
		t.Fatalf("stale continuation state after budget trim: %#v", decoded)
	}
}

func TestLargeBinaryDefaultProjectionAndExplicitOmission(t *testing.T) {
	env := newRBACTestEnv(t)
	conn, _ := env.registry.Get(rbacTestService)
	payload := bytes.Repeat([]byte{0xA5}, 2*1024*1024)
	if _, err := conn.DB().ExecContext(context.Background(), `CREATE TABLE binary_items (id INTEGER PRIMARY KEY, payload BLOB, note TEXT)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.DB().ExecContext(context.Background(), `INSERT INTO binary_items (payload, note) VALUES (?, ?)`, payload, "safe"); err != nil {
		t.Fatal(err)
	}
	// The writer fixture is deliberately confined to an in-memory SQLite test
	// database; it is never a production write path.
	env.createRole(t, "binary_reader", true, []model.RoleAccess{{ServiceName: rbacTestService, Component: "_table/*", VerbMask: model.VerbGet}})
	ctx := env.ctxFor(t, "binary_reader")
	defaultResult, err := env.srv.handleQuery(ctx, callReq(map[string]interface{}{
		"service": rbacTestService, "table": "binary_items", "limit": 1,
	}))
	expectOK(t)(defaultResult, err)
	if text := resultText(t, defaultResult); strings.Contains(text, "payload") || !strings.Contains(text, "safe") {
		t.Fatalf("default projection included binary payload or dropped safe column: %s", text)
	}
	explicitResult, err := env.srv.handleQuery(ctx, callReq(map[string]interface{}{
		"service": rbacTestService, "table": "binary_items", "fields": []interface{}{"payload"}, "limit": 1,
	}))
	expectOK(t)(explicitResult, err)
	text := resultText(t, explicitResult)
	if !strings.Contains(text, `"binary_omitted": true`) || !strings.Contains(text, fmt.Sprintf(`"byte_length": %d`, len(payload))) || strings.Contains(text, "\\u00a5") {
		t.Fatalf("explicit binary selection was not replaced with a bounded omission marker: %s", text)
	}
}

func TestExactDriverValues(t *testing.T) {
	stamp := time.Date(2026, 12, 13, 1, 2, 3, 123456700, time.FixedZone("east", 8*3600))
	for typ, want := range map[string]string{"bigint": "9007199254740993", "decimal": "1234567890123.0000000010", "numeric": "1234567890123.0000000010", "timestamp": "2026-12-13T01:02:03.1234567", "datetime2": "2026-12-13T01:02:03.1234567", "timestamptz": "2026-12-13T01:02:03.1234567+08:00", "datetimeoffset": "2026-12-13T01:02:03.1234567+08:00"} {
		var value any = stamp
		switch typ {
		case "bigint":
			value = int64(9007199254740993)
		case "decimal", "numeric":
			value = []byte(want)
		}
		row, _, _, err := normalizeMCPRow(map[string]any{"v": value}, map[string]string{"v": typ})
		if err != nil || row["v"] != want {
			t.Errorf("%s: %v %v", typ, row, err)
		}
	}
}
