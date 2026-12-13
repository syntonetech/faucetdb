package query

import (
	"strings"
	"testing"
)

func TestValidateIdentifier(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
		errMsg  string
	}{
		{"valid simple", "name", false, ""},
		{"valid underscore prefix", "_id", false, ""},
		{"valid with numbers", "col123", false, ""},
		{"valid mixed", "user_name_2", false, ""},
		{"empty", "", true, "cannot be empty"},
		{"starts with number", "1col", true, "only Unicode"},
		{"contains space", "col name", true, "only Unicode"},
		{"contains dash", "col-name", true, "only Unicode"},
		{"contains semicolon", "col;name", true, "only Unicode"},
		{"SQL injection attempt", "1; DROP TABLE--", true, "only Unicode"},
		{"Chinese identifier", "物料编码", false, ""},
		{"Chinese identifier with digits", "物料编码2", false, ""},
		{"combining mark", "cafe\u0301", false, ""},
		{"reserved word SELECT", "SELECT", true, "reserved word"},
		{"reserved word drop", "drop", true, "reserved word"},
		{"reserved word Union", "Union", true, "reserved word"},
		{"too long", strings.Repeat("a", 129), true, "too long"},
		{"max length ok", strings.Repeat("a", 128), false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateIdentifier(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Errorf("expected error for %q, got nil", tt.input)
				} else if tt.errMsg != "" && !strings.Contains(err.Error(), tt.errMsg) {
					t.Errorf("expected error containing %q, got %q", tt.errMsg, err.Error())
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error for %q: %v", tt.input, err)
				}
			}
		})
	}
}

func TestValidateIdentifiers(t *testing.T) {
	// All valid.
	err := ValidateIdentifiers([]string{"id", "name", "email"})
	if err != nil {
		t.Errorf("unexpected error: %v", err)
	}

	// One invalid.
	err = ValidateIdentifiers([]string{"id", "DROP", "email"})
	if err == nil {
		t.Error("expected error for reserved word, got nil")
	}
}

func TestNormalizeSchemaTableName(t *testing.T) {
	tests := []struct {
		name, driver, schema, want string
		wantErr                    bool
	}{
		{"short mssql", "mssql", "dbo", "T_BD_MATERIAL", false},
		{"mssql default schema", "mssql", "dbo", "dbo.T_BD_MATERIAL", false},
		{"postgres default schema", "postgres", "public", "public.t_bd_account", false},
		{"unicode short", "mssql", "dbo", "物料每日市场价格", false},
		{"unicode qualified", "mssql", "", "dbo.物料每日市场价格", false},
		{"custom schema", "postgres", "Team", "Team.MixedCase", false},
		{"schema case", "postgres", "Team", "team.MixedCase", true},
		{"pg byte truncation", "postgres", "public", "public." + strings.Repeat("中", 22), true},
		{"pg short truncation", "postgres", "public", strings.Repeat("a", 64), true},
		{"injection", "mssql", "dbo", "dbo.users;drop", true},
		{"unicode table", "mssql", "dbo", "dbo.V_物料每日市场价格", false},
		{"fallback schema", "postgres", "", "public.物料", false},
		{"different schema", "postgres", "public", "private.users", true},
		{"three part name", "mssql", "dbo", "db.dbo.users", true},
		{"four part name", "mssql", "dbo", "server.db.dbo.users", true},
		{"literal dot or delimited name", "mssql", "dbo", "[dbo].[users]", true},
		{"quoted name", "postgres", "public", `"public"."users"`, true},
		{"mysql qualified name", "mysql", "main", "main.users", true},
		{"empty segment", "postgres", "public", "public.", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeSchemaTableName(tt.want, tt.driver, tt.schema)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("NormalizeSchemaTableName(%q) = %q, want error", tt.want, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeSchemaTableName(%q): %v", tt.want, err)
			}
			want := tt.want
			if strings.Contains(want, ".") {
				want = strings.Split(want, ".")[1]
			}
			if got != want {
				t.Errorf("NormalizeSchemaTableName(%q) = %q, want %q", tt.want, got, want)
			}
		})
	}
}

func TestSanitizeStringValue(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		maxLen  int
		want    string
		wantErr bool
	}{
		{"normal string", "hello", 0, "hello", false},
		{"with null bytes", "hel\x00lo", 0, "hello", false},
		{"too long", "hello", 3, "", true},
		{"max length ok", "hello", 5, "hello", false},
		{"empty string", "", 0, "", false},
		{"default max len", strings.Repeat("x", 65535), 0, strings.Repeat("x", 65535), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SanitizeStringValue(tt.input, tt.maxLen)
			if tt.wantErr {
				if err == nil {
					t.Error("expected error, got nil")
				}
			} else {
				if err != nil {
					t.Errorf("unexpected error: %v", err)
				}
				if got != tt.want {
					t.Errorf("got %q, want %q", got, tt.want)
				}
			}
		})
	}
}
