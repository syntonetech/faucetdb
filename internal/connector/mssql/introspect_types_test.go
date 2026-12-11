package mssql

import "testing"

func TestMSSQLPreciseAndLocalTypeContract(t *testing.T) {
	for typ, want := range map[string]string{"decimal": "string(decimal)", "numeric": "string(decimal)", "bigint": "string(bigint)", "datetime2": "string(datetime-local)", "datetimeoffset": "string(date-time)"} {
		_, got := mapMSSQLType(typ)
		if got != want {
			t.Errorf("%s mapped to %q, want %q", typ, got, want)
		}
	}
	if goType, jsonType := mapMSSQLType("float"); goType != "float64" || jsonType != "number" {
		t.Errorf("float changed to %s/%s", goType, jsonType)
	}
}
