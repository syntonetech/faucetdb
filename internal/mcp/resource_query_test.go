package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/faucetdb/faucet/internal/model"
)

func readPageRPC(t *testing.T, e *rbacTestEnv, ctx context.Context, uri string) (string, int) {
	t.Helper()
	u, _ := json.Marshal(uri)
	res := e.srv.Server().HandleMessage(ctx, json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":`+string(u)+`}}`))
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var reply struct {
		Result struct{ Contents []struct{ URI, Text string } }
		Error  struct{ Code int }
	}
	if err = json.Unmarshal(b, &reply); err != nil {
		t.Fatal(err)
	}
	if reply.Error.Code != 0 {
		return "", reply.Error.Code
	}
	if len(reply.Result.Contents) != 1 || reply.Result.Contents[0].URI != uri {
		t.Fatalf("bad resource %s", b)
	}
	return reply.Result.Contents[0].Text, 0
}
func TestSchemaResourceDispatch(t *testing.T) {
	e := newRBACTestEnv(t)
	ctx := e.ctxFor(t, "readonly")
	const root = "faucet://schema/testdb"
	for _, tc := range []struct {
		q    string
		args map[string]any
	}{
		{"", nil},
		{"?offset=0&limit=500&include_columns=false&schema=other", map[string]any{"offset": 0, "limit": 500, "include_columns": false, "schema": "other"}},
		{"?limit=1", map[string]any{"limit": 1}}, {"?offset=1", map[string]any{"offset": 1}},
		{"?schema=%E4%B8%AD", map[string]any{"schema": "中"}}, {"?include_columns=true", map[string]any{"include_columns": true}},
		{"?offset=1&include_columns=true&limit=%31", map[string]any{"limit": 1, "offset": 1, "include_columns": true}},
		{"?limit=0&offset=-1", map[string]any{"limit": 0, "offset": -1}}, {"?limit=999&offset=999", map[string]any{"limit": 999, "offset": 999}},
		{"?schema=other&limit=1", map[string]any{"schema": "other", "limit": 1}},
	} {
		t.Run(tc.q, func(t *testing.T) {
			text, code := readPageRPC(t, e, ctx, root+tc.q)
			if code != 0 {
				t.Fatalf("resource error %d", code)
			}
			args := map[string]any{"service": rbacTestService}
			for k, v := range tc.args {
				args[k] = v
			}
			res, err := e.srv.handleListTables(ctx, callReq(args))
			expectOK(t)(res, err)
			if text != resultText(t, res) {
				t.Fatalf("catalog differs %s", text)
			}
		})
	}
	for _, q := range []string{"?limit=1&limit=2", "?limit=2&%6Cimit=3", "?x=1", "?include_columns=false&include_columns=true", "?schema=a&schema=b", "?offset=2&offset=1", "?limit=2&&offset=1", "?offset=1.2", "?schema=", "?schema=%FF", "?limit=1;offset=2", "?limit=%zz", "?include_columns=1", "?limit=999999999999999999999", "?limit=1#fragment", "%2Fother?offset=1"} {
		if _, code := readPageRPC(t, e, ctx, root+q); code == 0 {
			t.Errorf("accepted %s", q)
		}
	}
}
func TestSchemaResourceAccessAudit(t *testing.T) {
	e := newRBACTestEnv(t)
	var log bytes.Buffer
	e.srv.logger = slog.New(slog.NewJSONHandler(&log, nil))
	const u = "faucet://schema/testdb?include_columns=true&limit=1"
	for _, role := range []string{"otherservice", "norules", "scoped", "inactive", "nil"} {
		if _, code := readPageRPC(t, e, e.ctxFor(t, role), u); code == 0 || code == -32002 {
			t.Errorf("role %s code %d", role, code)
		}
	}
	e.createRole(t, "one", true, []model.RoleAccess{
		{ServiceName: rbacTestService, Component: "_schema", VerbMask: model.VerbGet},
		{ServiceName: rbacTestService, Component: "_schema/users", VerbMask: model.VerbGet},
		{ServiceName: rbacTestService, Component: "_table", VerbMask: model.VerbGet},
		{ServiceName: rbacTestService, Component: "_table/users", VerbMask: model.VerbGet}})
	log.Reset()
	text, code := readPageRPC(t, e, e.ctxFor(t, "one"), u)
	if code != 0 || !strings.Contains(text, "users") || strings.Contains(text, "orders") || !strings.Contains(text, "columns") || !strings.Contains(text, `"total": 1`) {
		t.Fatalf("bad page %d %s", code, text)
	}
	if !strings.Contains(log.String(), `"authorization_summary":"partial"`) || strings.Contains(log.String(), "orders") || strings.Contains(log.String(), "include_columns") {
		t.Fatal(log.String())
	}
}

func TestSchemaResourceScopeAndBudget(t *testing.T) {
	e := newRBACTestEnv(t)
	c, err := e.registry.Get(rbacTestService)
	if err != nil {
		t.Fatal(err)
	}
	ctx := e.ctxFor(t, "readonly")
	if _, err = c.DB().ExecContext(ctx, "CREATE TABLE 物料 (编号 TEXT)"); err != nil {
		t.Fatal(err)
	}
	const root = "faucet://schema/testdb"
	text, code := readPageRPC(t, e, ctx, "faucet://schema/%74estdb?limit=10&include_columns=true")
	if code != 0 || !strings.Contains(text, "编号") {
		t.Fatalf("Unicode or encoded service %d %s", code, text)
	}
	e.createRole(t, "legacy_schema", true, []model.RoleAccess{{ServiceName: rbacTestService, Component: "_schema/*", VerbMask: model.VerbGet}, {ServiceName: rbacTestService, Component: "_schema", VerbMask: model.VerbGet}})
	legacy := e.ctxFor(t, "legacy_schema")
	if _, code = readPageRPC(t, e, legacy, root); code != 0 {
		t.Fatal("lost plain schema access")
	}
	var logs bytes.Buffer
	e.srv.logger = slog.New(slog.NewJSONHandler(&logs, nil))
	// A legal but extremely wide schema cannot fit even one expanded object.
	if _, err = c.DB().ExecContext(ctx, "CREATE TABLE aaa (["+strings.Repeat("a", mcpResponseBudgetBytes)+"] TEXT)"); err != nil {
		t.Fatal(err)
	}
	text, code = readPageRPC(t, e, ctx, root+"?include_columns=true&limit=1")
	if code == 0 || code == -32002 || len(text) != 0 || !strings.Contains(logs.String(), "response_byte_budget") {
		t.Fatalf("budget code %d bytes %d logs %s", code, len(text), logs.String())
	}
}

// A resource is metadata even when it is paged. The schema grant, not
// a row grant, controls every URI. The fixture has orders and users.
func TestSchemaPageRoleMatrix(t *testing.T) {
	e := newRBACTestEnv(t)
	for _, tc := range []struct {
		role   string
		grants []string
		total  int
	}{
		{"schema", []string{"_schema", "_schema/*"}, 2},
		{"table", []string{"_table", "_table/*"}, -1},
		{"both", []string{"_table", "_schema", "_table/*", "_schema/*"}, 2},
		{"subset", []string{"_schema", "_schema/users", "_table", "_table/orders"}, 1},
		{"collection", []string{"_schema"}, 0},
		{"otherservice", nil, -1}, {"writer", nil, 2},
	} {
		if tc.grants != nil {
			var rules []model.RoleAccess
			for _, g := range tc.grants {
				rules = append(rules, model.RoleAccess{ServiceName: rbacTestService, Component: g, VerbMask: model.VerbGet})
			}
			e.createRole(t, tc.role, true, rules)
		}
		ctx := e.ctxFor(t, tc.role)
		for _, q := range []string{"", "?limit=1", "?offset=1", "?schema=other", "?include_columns=true", "?include_columns=true&offset=0&limit=1"} {
			t.Run(tc.role+"/"+q, func(t *testing.T) {
				text, code := readPageRPC(t, e, ctx, "faucet://schema/testdb"+q)
				if tc.total < 0 {
					if code == 0 || code == -32002 {
						t.Fatalf("expected authorization failure, got %d", code)
					}
					return
				}
				total := tc.total
				if strings.Contains(q, "schema=other") {
					total = 0
				}
				size := total
				if strings.Contains(q, "limit=1") {
					size = min(size, 1)
				} else if q == "?offset=1" {
					size = max(0, size-1)
				}
				var page struct {
					Total   int
					Objects []struct {
						Name    string
						Columns []json.RawMessage
					}
				}
				if code != 0 || json.Unmarshal([]byte(text), &page) != nil || page.Total != total || len(page.Objects) != size {
					t.Fatalf("unexpected page %d %s", code, text)
				}
				for _, obj := range page.Objects {
					if tc.role == "subset" && obj.Name != "users" {
						t.Fatal("object scope")
					}
					if (len(obj.Columns) > 0) != strings.Contains(q, "include_columns=true") {
						t.Fatal("column scope")
					}
				}
			})
		}
	}
}
