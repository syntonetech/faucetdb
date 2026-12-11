package postgres

import (
	"context"
	"fmt"
	"strings"

	"github.com/faucetdb/faucet/internal/connector"
	"github.com/faucetdb/faucet/internal/model"
)

// columnRow holds the result of querying information_schema.columns.
type columnRow struct {
	TableName  string  `db:"table_name"`
	ColumnName string  `db:"column_name"`
	DataType   string  `db:"data_type"`
	IsNullable string  `db:"is_nullable"`
	Default    *string `db:"column_default"`
	MaxLength  *int64  `db:"character_maximum_length"`
	Precision  *int64  `db:"numeric_precision"`
	Scale      *int64  `db:"numeric_scale"`
	Comment    string  `db:"column_comment"`
	Generated  string  `db:"is_generated"`
	Position   int     `db:"ordinal_position"`
	UDTName    string  `db:"udt_name"`
}

// tableRow holds the result of querying information_schema.tables.
type tableRow struct {
	TableName string `db:"table_name"`
	TableType string `db:"table_type"`
	Comment   string `db:"table_comment"`
}

// pkRow holds a primary key column mapping.
type pkRow struct {
	TableName  string `db:"table_name"`
	ColumnName string `db:"column_name"`
}

// fkRow holds a foreign key relationship.
type fkRow struct {
	ConstraintName   string `db:"constraint_name"`
	Position         int    `db:"position"`
	TableName        string `db:"table_name"`
	ColumnName       string `db:"column_name"`
	ReferencedTable  string `db:"referenced_table"`
	ReferencedColumn string `db:"referenced_column"`
	DeleteRule       string `db:"delete_rule"`
	UpdateRule       string `db:"update_rule"`
}

type indexRow struct {
	TableName  string  `db:"table_name"`
	IndexName  string  `db:"index_name"`
	IsUnique   bool    `db:"is_unique"`
	IsPrimary  bool    `db:"is_primary"`
	Method     string  `db:"method"`
	Predicate  *string `db:"predicate"`
	ColumnName *string `db:"column_name"`
	Included   bool    `db:"included"`
}

func normalizeIndexes(indexes []model.Index) []model.Index {
	if indexes == nil {
		return []model.Index{}
	}
	return indexes
}

// routineRow holds a stored procedure or function from information_schema.routines.
type routineRow struct {
	RoutineName string  `db:"routine_name"`
	RoutineType string  `db:"routine_type"`
	DataType    *string `db:"data_type"`
}

// IntrospectSchema returns the full schema for the configured PostgreSQL
// schema, including all tables, views, procedures, and functions.
func (c *PostgresConnector) IntrospectSchema(ctx context.Context) (*model.Schema, error) {
	// Fetch tables and views
	tables, err := c.fetchTables(ctx)
	if err != nil {
		return nil, fmt.Errorf("introspect tables: %w", err)
	}

	// Fetch all columns in the schema
	columns, err := c.fetchColumns(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("introspect columns: %w", err)
	}

	// Fetch primary keys
	pks, err := c.fetchPrimaryKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("introspect primary keys: %w", err)
	}

	// Fetch foreign keys
	fks, err := c.fetchForeignKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("introspect foreign keys: %w", err)
	}
	indexesByTable, err := c.fetchIndexMap(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("introspect indexes: %w", err)
	}

	// Build primary key lookup: table_name -> set of pk column names
	pkMap := make(map[string]map[string]bool)
	for _, pk := range pks {
		if pkMap[pk.TableName] == nil {
			pkMap[pk.TableName] = make(map[string]bool)
		}
		pkMap[pk.TableName][pk.ColumnName] = true
	}

	// Build foreign key lookup: table_name -> []ForeignKey
	fkMap := make(map[string][]model.ForeignKey)
	for _, fk := range fks {
		fkMap[fk.TableName] = append(fkMap[fk.TableName], model.ForeignKey{
			Name:             fk.ConstraintName,
			Position:         fk.Position,
			ColumnName:       fk.ColumnName,
			ReferencedTable:  fk.ReferencedTable,
			ReferencedColumn: fk.ReferencedColumn,
			OnDelete:         fk.DeleteRule,
			OnUpdate:         fk.UpdateRule,
		})
	}

	// Build column lookup: table_name -> []Column
	colMap := make(map[string][]model.Column)
	for _, col := range columns {
		isPK := pkMap[col.TableName] != nil && pkMap[col.TableName][col.ColumnName]
		isAuto := col.Default != nil && strings.Contains(*col.Default, "nextval")

		goType, jsonType := mapPostgresType(col.UDTName, col.DataType)

		colMap[col.TableName] = append(colMap[col.TableName], model.Column{
			Name:            col.ColumnName,
			Position:        col.Position,
			Type:            col.UDTName,
			GoType:          goType,
			JsonType:        jsonType,
			Nullable:        col.IsNullable == "YES",
			Default:         col.Default,
			MaxLength:       col.MaxLength,
			IsPrimaryKey:    isPK,
			IsAutoIncrement: isAuto,
			Precision:       col.Precision,
			Scale:           col.Scale,
			Comment:         col.Comment,
			Generated:       col.Generated != "NEVER",
		})
	}

	// Build primary key column name lists: table_name -> []string
	pkColMap := make(map[string][]string)
	for _, pk := range pks {
		pkColMap[pk.TableName] = append(pkColMap[pk.TableName], pk.ColumnName)
	}

	// Assemble table schemas
	schema := &model.Schema{}

	for _, t := range tables {
		ts := model.TableSchema{
			Schema:        c.schemaName,
			Name:          t.TableName,
			Indexes:       indexesByTable[t.TableName],
			IndexesStatus: "complete",
			Comment:       t.Comment,
			Columns:       colMap[t.TableName],
			PrimaryKey:    pkColMap[t.TableName],
			ForeignKeys:   fkMap[t.TableName],
		}

		if ts.Columns == nil {
			ts.Columns = []model.Column{}
		}
		if ts.PrimaryKey == nil {
			ts.PrimaryKey = []string{}
		}
		if ts.ForeignKeys == nil {
			ts.ForeignKeys = []model.ForeignKey{}
		}
		ts.Indexes = normalizeIndexes(ts.Indexes)

		switch t.TableType {
		case "VIEW":
			ts.Type = "view"
			schema.Views = append(schema.Views, ts)
		default:
			ts.Type = "table"
			schema.Tables = append(schema.Tables, ts)
		}
	}

	// Fetch procedures and functions
	routines, err := c.fetchRoutines(ctx)
	if err != nil {
		return nil, fmt.Errorf("introspect routines: %w", err)
	}

	for _, r := range routines {
		sp := model.StoredProcedure{Name: r.RoutineName, ReturnTypeStatus: "null"}
		if r.DataType != nil {
			sp.ReturnType = *r.DataType
			sp.ReturnTypeStatus = "available"
		}
		switch strings.ToUpper(r.RoutineType) {
		case "PROCEDURE":
			sp.Type = "procedure"
			schema.Procedures = append(schema.Procedures, sp)
		default:
			sp.Type = "function"
			schema.Functions = append(schema.Functions, sp)
		}
	}

	// Ensure nil slices are empty slices for clean JSON
	if schema.Tables == nil {
		schema.Tables = []model.TableSchema{}
	}
	if schema.Views == nil {
		schema.Views = []model.TableSchema{}
	}
	if schema.Procedures == nil {
		schema.Procedures = []model.StoredProcedure{}
	}
	if schema.Functions == nil {
		schema.Functions = []model.StoredProcedure{}
	}

	return schema, nil
}

// IntrospectTable returns the schema for a single table or view.
func (c *PostgresConnector) IntrospectTable(ctx context.Context, tableName string) (*model.TableSchema, error) {
	// Verify the table exists and get its type
	const tableQuery = `SELECT t.table_name, t.table_type, COALESCE(obj_description(cls.oid,'pg_class'),'') AS table_comment
		FROM information_schema.tables t JOIN pg_namespace ns ON ns.nspname=t.table_schema
		JOIN pg_class cls ON cls.relnamespace=ns.oid AND cls.relname=t.table_name
		WHERE t.table_schema = $1 AND t.table_name = $2`

	var t tableRow
	if err := c.db.GetContext(ctx, &t, tableQuery, c.schemaName, tableName); err != nil {
		return nil, fmt.Errorf("table %q not found in schema %q: %w", tableName, c.schemaName, err)
	}

	// Fetch columns for this specific table
	columns, err := c.fetchColumns(ctx, tableName)
	if err != nil {
		return nil, fmt.Errorf("introspect columns for %q: %w", tableName, err)
	}

	// Fetch primary keys for this table
	const pkQuery = `SELECT kcu.table_name, kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
		WHERE tc.constraint_type = 'PRIMARY KEY'
			AND tc.table_schema = $1
			AND tc.table_name = $2`

	var pks []pkRow
	if err := c.db.SelectContext(ctx, &pks, pkQuery, c.schemaName, tableName); err != nil {
		return nil, fmt.Errorf("introspect primary keys for %q: %w", tableName, err)
	}

	pkSet := make(map[string]bool, len(pks))
	pkCols := make([]string, 0, len(pks))
	for _, pk := range pks {
		pkSet[pk.ColumnName] = true
		pkCols = append(pkCols, pk.ColumnName)
	}

	// Fetch foreign keys for this table
	const fkQuery = `SELECT
			tc.constraint_name,
			kcu.ordinal_position AS position,
			tc.table_name,
			kcu.column_name,
			ccu.table_name AS referenced_table,
			ccu.column_name AS referenced_column,
			rc.delete_rule,
			rc.update_rule
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
		JOIN information_schema.constraint_column_usage ccu
			ON tc.constraint_name = ccu.constraint_name
			AND tc.constraint_schema = ccu.constraint_schema
			AND kcu.position_in_unique_constraint = ccu.ordinal_position
		JOIN information_schema.referential_constraints rc
			ON tc.constraint_name = rc.constraint_name
			AND tc.constraint_schema = rc.constraint_schema
		WHERE tc.constraint_type = 'FOREIGN KEY'
			AND tc.table_schema = $1
			AND tc.table_name = $2
		ORDER BY tc.constraint_name, kcu.ordinal_position`

	var fks []fkRow
	if err := c.db.SelectContext(ctx, &fks, fkQuery, c.schemaName, tableName); err != nil {
		return nil, fmt.Errorf("introspect foreign keys for %q: %w", tableName, err)
	}

	foreignKeys := make([]model.ForeignKey, 0, len(fks))
	for _, fk := range fks {
		foreignKeys = append(foreignKeys, model.ForeignKey{
			Name:             fk.ConstraintName,
			Position:         fk.Position,
			ColumnName:       fk.ColumnName,
			ReferencedTable:  fk.ReferencedTable,
			ReferencedColumn: fk.ReferencedColumn,
			OnDelete:         fk.DeleteRule,
			OnUpdate:         fk.UpdateRule,
		})
	}
	indexes, err := c.fetchIndexes(ctx, tableName)
	if err != nil {
		return nil, fmt.Errorf("introspect indexes for %q: %w", tableName, err)
	}
	indexes = normalizeIndexes(indexes)

	// Build columns with pk/auto-increment info
	modelColumns := make([]model.Column, 0, len(columns))
	for _, col := range columns {
		isPK := pkSet[col.ColumnName]
		isAuto := col.Default != nil && strings.Contains(*col.Default, "nextval")
		goType, jsonType := mapPostgresType(col.UDTName, col.DataType)

		modelColumns = append(modelColumns, model.Column{
			Name:            col.ColumnName,
			Position:        col.Position,
			Type:            col.UDTName,
			GoType:          goType,
			JsonType:        jsonType,
			Nullable:        col.IsNullable == "YES",
			Default:         col.Default,
			MaxLength:       col.MaxLength,
			IsPrimaryKey:    isPK,
			IsAutoIncrement: isAuto,
			Precision:       col.Precision,
			Scale:           col.Scale,
			Comment:         col.Comment,
			Generated:       col.Generated != "NEVER",
		})
	}

	tableType := "table"
	if t.TableType == "VIEW" {
		tableType = "view"
	}

	return &model.TableSchema{
		Schema:        c.schemaName,
		Name:          tableName,
		Type:          tableType,
		Comment:       t.Comment,
		Columns:       modelColumns,
		PrimaryKey:    pkCols,
		ForeignKeys:   foreignKeys,
		Indexes:       indexes,
		IndexesStatus: "complete",
	}, nil
}

// GetTableNames returns a list of all table names in the configured schema.
func (c *PostgresConnector) GetTableNames(ctx context.Context) ([]string, error) {
	const query = `SELECT table_name FROM information_schema.tables
		WHERE table_schema = $1 AND table_type = 'BASE TABLE'
		ORDER BY table_name`

	var names []string
	if err := c.db.SelectContext(ctx, &names, query, c.schemaName); err != nil {
		return nil, fmt.Errorf("get table names: %w", err)
	}
	return names, nil
}

// GetStoredProcedures returns all stored procedures and functions in the
// configured schema.
func (c *PostgresConnector) GetStoredProcedures(ctx context.Context) ([]model.StoredProcedure, error) {
	routines, err := c.fetchRoutines(ctx)
	if err != nil {
		return nil, err
	}

	result := make([]model.StoredProcedure, 0, len(routines))
	for _, r := range routines {
		sp := model.StoredProcedure{Name: r.RoutineName, ReturnTypeStatus: "null"}
		if r.DataType != nil {
			sp.ReturnType = *r.DataType
			sp.ReturnTypeStatus = "available"
		}
		switch strings.ToUpper(r.RoutineType) {
		case "PROCEDURE":
			sp.Type = "procedure"
		default:
			sp.Type = "function"
		}
		result = append(result, sp)
	}
	return result, nil
}

// --- internal fetch helpers ---

func (c *PostgresConnector) fetchTables(ctx context.Context) ([]tableRow, error) {
	const query = `SELECT t.table_name, t.table_type, COALESCE(obj_description(cls.oid,'pg_class'),'') AS table_comment
		FROM information_schema.tables t JOIN pg_namespace ns ON ns.nspname=t.table_schema
		JOIN pg_class cls ON cls.relnamespace=ns.oid AND cls.relname=t.table_name
		WHERE t.table_schema = $1
		ORDER BY table_name`

	var rows []tableRow
	if err := c.db.SelectContext(ctx, &rows, query, c.schemaName); err != nil {
		return nil, err
	}
	return rows, nil
}

func (c *PostgresConnector) fetchColumns(ctx context.Context, tableName string) ([]columnRow, error) {
	query := `SELECT
			c.table_name,
			c.column_name,
			c.data_type,
			c.is_nullable,
			c.column_default,
			c.character_maximum_length,
			c.numeric_precision,
			c.numeric_scale,
			c.is_generated,
			c.ordinal_position,
			c.udt_name,
			COALESCE(col_description(cls.oid, a.attnum), '') AS column_comment
		FROM information_schema.columns c
		JOIN pg_namespace ns ON ns.nspname=c.table_schema
		JOIN pg_class cls ON cls.relnamespace=ns.oid AND cls.relname=c.table_name
		JOIN pg_attribute a ON a.attrelid=cls.oid AND a.attname=c.column_name
		WHERE c.table_schema = $1`

	args := []interface{}{c.schemaName}

	if tableName != "" {
		query += ` AND c.table_name = $2`
		args = append(args, tableName)
	}

	query += ` ORDER BY c.table_name, c.ordinal_position`

	var rows []columnRow
	if err := c.db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (c *PostgresConnector) fetchPrimaryKeys(ctx context.Context) ([]pkRow, error) {
	const query = `SELECT kcu.table_name, kcu.column_name
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
		WHERE tc.constraint_type = 'PRIMARY KEY'
			AND tc.table_schema = $1`

	var rows []pkRow
	if err := c.db.SelectContext(ctx, &rows, query, c.schemaName); err != nil {
		return nil, err
	}
	return rows, nil
}

func (c *PostgresConnector) fetchForeignKeys(ctx context.Context) ([]fkRow, error) {
	const query = `SELECT
			tc.constraint_name,
			kcu.ordinal_position AS position,
			tc.table_name,
			kcu.column_name,
			ccu.table_name AS referenced_table,
			ccu.column_name AS referenced_column,
			rc.delete_rule,
			rc.update_rule
		FROM information_schema.table_constraints tc
		JOIN information_schema.key_column_usage kcu
			ON tc.constraint_name = kcu.constraint_name
			AND tc.table_schema = kcu.table_schema
		JOIN information_schema.constraint_column_usage ccu
			ON tc.constraint_name = ccu.constraint_name
			AND tc.constraint_schema = ccu.constraint_schema
			AND kcu.position_in_unique_constraint = ccu.ordinal_position
		JOIN information_schema.referential_constraints rc
			ON tc.constraint_name = rc.constraint_name
			AND tc.constraint_schema = rc.constraint_schema
		WHERE tc.constraint_type = 'FOREIGN KEY'
			AND tc.table_schema = $1
		ORDER BY tc.table_name, tc.constraint_name, kcu.ordinal_position`

	var rows []fkRow
	if err := c.db.SelectContext(ctx, &rows, query, c.schemaName); err != nil {
		return nil, err
	}
	return rows, nil
}

func (c *PostgresConnector) fetchRoutines(ctx context.Context) ([]routineRow, error) {
	const query = `SELECT routine_name, routine_type, data_type
		FROM information_schema.routines
		WHERE routine_schema = $1
		ORDER BY routine_name`

	var rows []routineRow
	if err := c.db.SelectContext(ctx, &rows, query, c.schemaName); err != nil {
		return nil, err
	}
	return rows, nil
}

func (c *PostgresConnector) fetchIndexes(ctx context.Context, tableName string) ([]model.Index, error) {
	byTable, err := c.fetchIndexMap(ctx, tableName)
	if err != nil {
		return nil, err
	}
	return byTable[tableName], nil
}

func (c *PostgresConnector) fetchIndexMap(ctx context.Context, tableName string) (map[string][]model.Index, error) {
	const q = `SELECT tbl.relname AS table_name, i.relname AS index_name, ix.indisunique AS is_unique, ix.indisprimary AS is_primary,
		am.amname AS method, pg_get_expr(ix.indpred, ix.indrelid) AS predicate,
		att.attname AS column_name, (key.ordinality > ix.indnkeyatts) AS included
		FROM pg_class tbl
		JOIN pg_namespace ns ON ns.oid = tbl.relnamespace
		JOIN pg_index ix ON ix.indrelid = tbl.oid
		JOIN pg_class i ON i.oid = ix.indexrelid
		JOIN pg_am am ON am.oid = i.relam
		JOIN LATERAL unnest(ix.indkey) WITH ORDINALITY AS key(attnum, ordinality) ON true
		LEFT JOIN pg_attribute att ON att.attrelid = tbl.oid AND att.attnum = key.attnum
		WHERE ns.nspname = $1 AND ($2='' OR tbl.relname = $2)
		ORDER BY tbl.relname, i.relname, key.ordinality`
	var rows []indexRow
	if err := c.db.SelectContext(ctx, &rows, q, c.schemaName, tableName); err != nil {
		return nil, err
	}
	byName := make(map[string]map[string]*model.Index)
	order := make(map[string][]string)
	for _, r := range rows {
		if byName[r.TableName] == nil {
			byName[r.TableName] = make(map[string]*model.Index)
		}
		idx := byName[r.TableName][r.IndexName]
		if idx == nil {
			idx = &model.Index{Name: r.IndexName, Columns: []string{}, IsUnique: r.IsUnique, IsPrimary: r.IsPrimary, Method: r.Method}
			if r.Predicate != nil {
				idx.Predicate = *r.Predicate
			}
			byName[r.TableName][r.IndexName] = idx
			order[r.TableName] = append(order[r.TableName], r.IndexName)
		}
		if r.ColumnName == nil {
			continue
		}
		if r.Included {
			idx.IncludedColumns = append(idx.IncludedColumns, *r.ColumnName)
		} else {
			idx.Columns = append(idx.Columns, *r.ColumnName)
		}
	}
	out := make(map[string][]model.Index, len(order))
	for table, names := range order {
		items := make([]model.Index, 0, len(names))
		for _, name := range names {
			items = append(items, *byName[table][name])
		}
		out[table] = items
	}
	return out, nil
}

func (c *PostgresConnector) ListCatalog(ctx context.Context, schemaName, search, objectType string) ([]connector.CatalogObject, error) {
	if schemaName == "" {
		schemaName = c.schemaName
	}
	if schemaName != c.schemaName {
		return []connector.CatalogObject{}, nil
	}
	const q = `SELECT n.nspname AS schema_name, cls.relname AS table_name,
		CASE cls.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END AS object_type
		FROM pg_class cls JOIN pg_namespace n ON n.oid=cls.relnamespace
		WHERE n.nspname=$1 AND cls.relkind IN ('r','p','v','m')
		AND ($2='' OR strpos(lower(cls.relname), lower($2))>0)
		AND ($3='' OR lower(CASE cls.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END)=lower($3))
		ORDER BY n.nspname, cls.relname`
	var rows []struct {
		Schema string `db:"schema_name"`
		Name   string `db:"table_name"`
		Type   string `db:"object_type"`
	}
	if err := c.db.SelectContext(ctx, &rows, q, schemaName, search, objectType); err != nil {
		return nil, err
	}
	out := make([]connector.CatalogObject, 0, len(rows))
	for _, r := range rows {
		out = append(out, connector.CatalogObject{Schema: r.Schema, Name: r.Name, Type: r.Type})
	}
	return out, nil
}

func (c *PostgresConnector) SearchCatalog(ctx context.Context, schemaName, term, objectType string) ([]connector.SchemaMatch, error) {
	if schemaName == "" {
		schemaName = c.schemaName
	}
	if schemaName != c.schemaName {
		return []connector.SchemaMatch{}, nil
	}
	const q = `SELECT n.nspname AS schema_name, cls.relname AS object_name,
		CASE cls.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END AS object_type,
		'' AS matched_column, 'object_name' AS match_reason, COALESCE(obj_description(cls.oid,'pg_class'),'') AS comment
		FROM pg_class cls JOIN pg_namespace n ON n.oid=cls.relnamespace
		WHERE n.nspname=$1 AND cls.relkind IN ('r','p','v','m') AND strpos(lower(cls.relname),lower($2))>0
		AND ($3='' OR lower(CASE cls.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END)=lower($3))
	UNION ALL
	SELECT n.nspname, cls.relname, CASE cls.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END,
		a.attname, CASE WHEN strpos(lower(a.attname),lower($2))>0 THEN 'column_name' ELSE 'column_comment' END,
		COALESCE(col_description(cls.oid,a.attnum),'')
		FROM pg_class cls JOIN pg_namespace n ON n.oid=cls.relnamespace JOIN pg_attribute a ON a.attrelid=cls.oid
		WHERE n.nspname=$1 AND cls.relkind IN ('r','p','v','m') AND a.attnum>0 AND NOT a.attisdropped
		AND (strpos(lower(a.attname),lower($2))>0 OR strpos(lower(COALESCE(col_description(cls.oid,a.attnum),'')),lower($2))>0)
		AND ($3='' OR lower(CASE cls.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END)=lower($3))
	ORDER BY schema_name, object_name, matched_column`
	var rows []struct {
		Schema  string `db:"schema_name"`
		Name    string `db:"object_name"`
		Type    string `db:"object_type"`
		Column  string `db:"matched_column"`
		Reason  string `db:"match_reason"`
		Comment string `db:"comment"`
	}
	if err := c.db.SelectContext(ctx, &rows, q, schemaName, term, objectType); err != nil {
		return nil, err
	}
	out := make([]connector.SchemaMatch, 0, len(rows))
	for _, r := range rows {
		out = append(out, connector.SchemaMatch{CatalogObject: connector.CatalogObject{Schema: r.Schema, Name: r.Name, Type: r.Type}, MatchedColumn: r.Column, MatchReason: r.Reason, Comment: r.Comment})
	}
	return out, nil
}

// mapPostgresType maps a PostgreSQL UDT name and data_type to a Go type string
// and a JSON Schema type string.
func mapPostgresType(udtName, dataType string) (goType, jsonType string) {
	switch strings.ToLower(udtName) {
	case "int2", "smallint":
		return "int32", "integer"
	case "int4", "integer", "serial":
		return "int32", "integer"
	case "int8", "bigint", "bigserial":
		return "int64", "string(bigint)"
	case "float4", "real":
		return "float32", "number"
	case "float8", "double precision":
		return "float64", "number"
	case "numeric", "decimal":
		return "string", "string(decimal)"
	case "varchar", "character varying", "char", "character", "text", "name", "citext":
		return "string", "string"
	case "bool", "boolean":
		return "bool", "boolean"
	case "timestamp", "timestamp without time zone":
		return "time.Time", "string(datetime-local)"
	case "timestamptz", "timestamp with time zone":
		return "time.Time", "string(date-time)"
	case "date":
		return "time.Time", "string(date)"
	case "time", "timetz", "time without time zone", "time with time zone":
		return "string", "string(time)"
	case "uuid":
		return "string", "string(uuid)"
	case "json", "jsonb":
		return "interface{}", "object"
	case "bytea":
		return "[]byte", "string(byte)"
	case "inet", "cidr", "macaddr":
		return "string", "string"
	case "interval":
		return "string", "string"
	case "point", "line", "lseg", "box", "path", "polygon", "circle":
		return "string", "string"
	case "xml":
		return "string", "string"
	case "money":
		return "string", "string"
	case "tsvector", "tsquery":
		return "string", "string"
	default:
		// Fall back to the data_type column for USER-DEFINED or ARRAY types
		lower := strings.ToLower(dataType)
		if lower == "array" {
			return "interface{}", "array"
		}
		if lower == "user-defined" {
			return "string", "string"
		}
		return "interface{}", "string"
	}
}
