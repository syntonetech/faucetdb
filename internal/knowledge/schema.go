package knowledge

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

//go:embed Faucet-Business-Knowledge-1.0.0.schema.json Faucet-Business-Knowledge-1.0.0.example.json
var schemaFS embed.FS

var (
	compiledSchema *jsonschema.Schema
	schemaOnce     sync.Once
	schemaErr      error
)

var (
	sensitiveFieldPattern       = regexp.MustCompile(`(?i)(^|[_-])(password|passwd|pwd|secret|api[_-]?key|access[_-]?token|refresh[_-]?token|credential|dsn|connection[_-]?string)([_-]|$)`)
	credentialAssignmentPattern = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|api[_-]?key|access[_-]?token|refresh[_-]?token|credential|dsn|connection[_-]?string)\s*=\s*[^\s,;]+`)
	credentialURIpattern        = regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql|mssql|sqlserver|oracle|snowflake)://[^\s/:@]+:[^\s@]+@`)
	faucetKeyPattern            = regexp.MustCompile(`(?i)\bfaucet_[a-z0-9_-]{24,}\b`)
)

func getSchema() (*jsonschema.Schema, error) {
	schemaOnce.Do(func() {
		data, err := schemaFS.ReadFile("Faucet-Business-Knowledge-1.0.0.schema.json")
		if err != nil {
			schemaErr = err
			return
		}
		var doc any
		if err = json.Unmarshal(data, &doc); err != nil {
			schemaErr = err
			return
		}
		compiler := jsonschema.NewCompiler()
		compiler.AssertFormat()
		if err = compiler.AddResource("urn:faucet:business-knowledge:1.0.0", doc); err != nil {
			schemaErr = err
			return
		}
		compiledSchema, schemaErr = compiler.Compile("urn:faucet:business-knowledge:1.0.0")
	})
	return compiledSchema, schemaErr
}

// DecodeUniqueJSON parses JSON while rejecting duplicate object properties.
// The returned generic value is also the input passed to the JSON Schema.
func DecodeUniqueJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	value, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("multiple JSON values are not allowed")
		}
		return nil, err
	}
	return value, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return token, nil
	}
	switch delim {
	case '{':
		object := make(map[string]any)
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key, ok := keyToken.(string)
			if !ok {
				return nil, errors.New("object key must be a string")
			}
			if _, exists := object[key]; exists {
				return nil, fmt.Errorf("duplicate JSON property %q", key)
			}
			value, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			object[key] = value
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return object, nil
	case '[':
		items := make([]any, 0)
		for dec.More() {
			item, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return items, nil
	default:
		return nil, fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
}

func ValidateExchange(data []byte) (*ExchangeFile, []ValidationIssue) {
	if len(data) > MaxImportBytes {
		return nil, []ValidationIssue{{Pointer: "/", Message: "import exceeds 32 MiB"}}
	}
	root, err := DecodeUniqueJSON(data)
	if err != nil {
		return nil, []ValidationIssue{{Pointer: "/", Message: "invalid JSON: " + err.Error()}}
	}
	object, ok := root.(map[string]any)
	if !ok {
		return nil, []ValidationIssue{{Pointer: "/", Message: "JSON document must be an object"}}
	}
	if issue := findCredentialContent(root, ""); issue != nil {
		return nil, []ValidationIssue{*issue}
	}
	version, _ := object["schema_version"].(string)
	if version != SchemaVersion {
		return nil, []ValidationIssue{{Pointer: "/schema_version", Message: "only schema version 1.0.0 is accepted"}}
	}
	schema, err := getSchema()
	if err != nil {
		return nil, []ValidationIssue{{Pointer: "/", Message: "schema validator unavailable: " + err.Error()}}
	}
	if err := schema.Validate(root); err != nil {
		return nil, []ValidationIssue{{Pointer: "/", Message: err.Error()}}
	}
	canonical, err := json.Marshal(root)
	if err != nil {
		return nil, []ValidationIssue{{Pointer: "/", Message: "could not normalize JSON"}}
	}
	var file ExchangeFile
	decoder := json.NewDecoder(bytes.NewReader(canonical))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return nil, []ValidationIssue{{Pointer: "/", Message: "invalid exchange data: " + err.Error()}}
	}
	if len(file.Items) > MaxItemsPerImport {
		return nil, []ValidationIssue{{Pointer: "/items", Message: "at most 10,000 knowledge items are allowed"}}
	}
	seen := make(map[string]bool, len(file.Items))
	for i, item := range file.Items {
		encoded, _ := json.Marshal(item)
		if len(encoded) > MaxKnowledgeBytes {
			return nil, []ValidationIssue{{Pointer: fmt.Sprintf("/items/%d", i), Message: "knowledge item exceeds 32 KiB"}}
		}
		unique := item.Key + "\x00" + item.Locale
		if seen[unique] {
			return nil, []ValidationIssue{{Pointer: fmt.Sprintf("/items/%d/key", i), Message: "duplicate natural key and locale in one file"}}
		}
		seen[unique] = true
		if err := validateKindTargets(item); err != nil {
			return nil, []ValidationIssue{{Pointer: fmt.Sprintf("/items/%d/targets", i), Message: err.Error()}}
		}
		for field, value := range map[string]string{"label": item.Source.Label, "reference": item.Source.Reference} {
			if strings.Contains(strings.ToLower(value), "password=") || strings.Contains(strings.ToLower(value), "token=") || strings.Contains(strings.ToLower(value), "api_key=") {
				return nil, []ValidationIssue{{Pointer: fmt.Sprintf("/items/%d/source/%s", i, field), Message: "source metadata must not contain credentials"}}
			}
		}
	}
	return &file, nil
}

func findCredentialContent(value any, pointer string) *ValidationIssue {
	switch current := value.(type) {
	case map[string]any:
		for key, child := range current {
			path := pointer + "/" + strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1")
			if sensitiveFieldPattern.MatchString(key) {
				return &ValidationIssue{Pointer: path, Message: "credential and API key fields are not allowed in knowledge"}
			}
			if issue := findCredentialContent(child, path); issue != nil {
				return issue
			}
		}
	case []any:
		for i, child := range current {
			if issue := findCredentialContent(child, fmt.Sprintf("%s/%d", pointer, i)); issue != nil {
				return issue
			}
		}
	case string:
		if credentialAssignmentPattern.MatchString(current) || credentialURIpattern.MatchString(current) || faucetKeyPattern.MatchString(current) {
			return &ValidationIssue{Pointer: pointer, Message: "credential-like content is not allowed in knowledge"}
		}
	}
	return nil
}

func validateKindTargets(item ExchangeItem) error {
	count := len(item.Targets)
	switch item.Kind {
	case "A":
		if count != 0 {
			return errors.New("A datasource knowledge must not have physical targets")
		}
	case "B", "C":
		if count != 1 {
			return errors.New("B and C knowledge require exactly one target")
		}
	case "D":
		if count < 2 {
			return errors.New("D relationship knowledge requires at least two targets")
		}
	case "E":
		artifact, _ := item.Payload["artifact_type"].(string)
		if (artifact == "verified_sql" || artifact == "query_template") && count == 0 {
			return errors.New("SQL and query-template knowledge require explicit target objects")
		}
	default:
		return errors.New("unsupported knowledge kind")
	}
	if count > MaxKnowledgeTargets {
		return errors.New("at most 20 targets are allowed")
	}
	return nil
}
