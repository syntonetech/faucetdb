// Package query provides filter parsing, query building, and SQL injection
// prevention for the Faucet API layer. It converts DreamFactory-compatible
// filter expressions into parameterized SQL WHERE clauses.
package query

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// sqlReservedWords contains SQL keywords that cannot be used as identifiers.
// This is a defense-in-depth measure; parameterization handles most injection,
// but rejecting reserved words as column names prevents query structure attacks.
var sqlReservedWords = map[string]bool{
	"SELECT": true, "INSERT": true, "UPDATE": true, "DELETE": true,
	"DROP": true, "CREATE": true, "ALTER": true, "TRUNCATE": true,
	"EXEC": true, "EXECUTE": true, "UNION": true, "INTO": true,
	"FROM": true, "WHERE": true, "TABLE": true, "DATABASE": true,
	"GRANT": true, "REVOKE": true, "INDEX": true, "VIEW": true,
	"PROCEDURE": true, "FUNCTION": true, "TRIGGER": true, "SCHEMA": true,
}

// ValidateIdentifier ensures a SQL identifier (column name, table name) is safe.
// It rejects empty strings, strings over 128 characters, strings that don't
// match the identifier pattern, and SQL reserved words.
func ValidateIdentifier(name string) error {
	if len(name) == 0 {
		return fmt.Errorf("identifier cannot be empty")
	}
	if utf8.RuneCountInString(name) > 128 {
		return fmt.Errorf("identifier too long (max 128 chars): %q", name)
	}
	for i, r := range name {
		valid := r == '_' || unicode.IsLetter(r)
		if i > 0 {
			valid = valid || unicode.IsDigit(r) || unicode.IsMark(r)
		}
		if !valid {
			return fmt.Errorf("invalid identifier %q: only Unicode letters, digits, combining marks, and underscore are allowed", name)
		}
	}
	if sqlReservedWords[strings.ToUpper(name)] {
		return fmt.Errorf("identifier %q is a SQL reserved word", name)
	}
	return nil
}

// ValidateIdentifiers validates multiple identifiers, returning the first error found.
func ValidateIdentifiers(names []string) error {
	for _, name := range names {
		if err := ValidateIdentifier(name); err != nil {
			return err
		}
	}
	return nil
}

// NormalizeSchemaTableName converts the optional schema.table spelling used by
// SQL Server and PostgreSQL callers to Faucet's existing short table identity.
// Only the configured schema is accepted, so the authorization identity stays
// the same as for a short name and callers cannot expand their schema scope.
// Delimited names and names containing literal dots are intentionally outside
// this API's grammar; SQL identifiers are quoted later by the connector.
func NormalizeSchemaTableName(name, driver, defaultSchema string) (string, error) {
	// PostgreSQL truncates overlong quoted identifiers before lookup.
	parts := strings.SplitN(name, ".", 3)
	if driver == "postgres" && (len(parts[0]) > 63 || len(parts) == 2 && len(parts[1]) > 63 || len(defaultSchema) > 63) {
		return "", fmt.Errorf("PostgreSQL identifiers must fit in 63 bytes")
	}
	if len(parts) == 1 {
		if err := ValidateIdentifier(parts[0]); err != nil {
			return "", err
		}
		return parts[0], nil
	}
	if len(parts) != 2 {
		return "", fmt.Errorf("only a short table name or schema.table is supported")
	}
	if driver != "mssql" && driver != "postgres" {
		return "", fmt.Errorf("schema-qualified names are supported only for SQL Server and PostgreSQL")
	}
	if defaultSchema == "" {
		switch driver {
		case "mssql":
			defaultSchema = "dbo"
		case "postgres":
			defaultSchema = "public"
		}
	}
	if err := ValidateIdentifier(parts[0]); err != nil {
		return "", fmt.Errorf("invalid schema name: %w", err)
	}
	if err := ValidateIdentifier(parts[1]); err != nil {
		return "", fmt.Errorf("invalid table name: %w", err)
	}
	if defaultSchema == "" || parts[0] != defaultSchema {
		return "", fmt.Errorf("only the configured schema is available")
	}
	return parts[1], nil
}

// SanitizeStringValue removes null bytes and validates string length.
// This is a secondary defense; parameterization is the primary protection.
func SanitizeStringValue(val string, maxLen int) (string, error) {
	if maxLen <= 0 {
		maxLen = 65535
	}
	// Remove null bytes which can cause issues in some databases.
	val = strings.ReplaceAll(val, "\x00", "")
	if len(val) > maxLen {
		return "", fmt.Errorf("string value too long (max %d chars)", maxLen)
	}
	return val, nil
}
