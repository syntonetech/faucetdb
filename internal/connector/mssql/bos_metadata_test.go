package mssql

import "testing"

func TestParseKingdeeBOSFieldDescriptions(t *testing.T) {
	root := `<FormMetadata><BusinessInfo><BusinessInfo><Elements>
		<HeadEntity><Key>FBillHead</Key><EntryName>T_BD_MATERIAL</EntryName><TableName>T_BD_MATERIAL</TableName></HeadEntity>
		<TextField><Key>FNumber</Key><FieldName>FNUMBER</FieldName><EntityKey>FBillHead</EntityKey><Name><LocaleValue Key="2052">物料编码</LocaleValue><LocaleValue Key="1033">Number</LocaleValue></Name></TextField>
		<TextField><Key>FName</Key><FieldName>FNAME</FieldName><EntityKey>FBillHead</EntityKey><Name>名称</Name></TextField>
	</Elements></BusinessInfo></BusinessInfo></FormMetadata>`
	extension := `<FormMetadata><BusinessInfo><BusinessInfo><Elements>
		<TextField action="edit"><Key>FName</Key><FieldName>FNAME</FieldName><EntityKey>FBillHead</EntityKey><Name>物料名称</Name></TextField>
		<TextField><Key>FSpecification</Key><FieldName>FSPECIFICATION</FieldName><EntityKey>FBillHead</EntityKey><Name>规格型号</Name></TextField>
	</Elements></BusinessInfo></BusinessInfo></FormMetadata>`
	got := parseBOSFieldDescriptions([]bosDefinition{
		{FormID: "BD_MATERIAL", ModelTypeID: 100, KernelXML: root},
		{FormID: "BD_MATERIAL_EXT", BaseObjectID: "BD_MATERIAL", ModelTypeID: 100, KernelXML: extension},
	})
	columns := got["t_bd_material"]
	if columns["fnumber"] != "物料编码" {
		t.Fatalf("localized BOS description = %q, want 物料编码", columns["fnumber"])
	}
	if columns["fname"] != "物料名称" {
		t.Fatalf("inherited override = %q, want 物料名称", columns["fname"])
	}
	if columns["fspecification"] != "规格型号" {
		t.Fatalf("extension field = %q, want 规格型号", columns["fspecification"])
	}
}

func TestParseKingdeeBOSFieldDescriptionsSkipsUnrelatedDefinitions(t *testing.T) {
	got := parseBOSFieldDescriptions([]bosDefinition{
		{FormID: "not-standard", ModelTypeID: 200, KernelXML: `<bad`},
		{FormID: "bad-xml", ModelTypeID: 100, KernelXML: `<bad`},
	})
	if len(got) != 0 {
		t.Fatalf("unexpected mappings from unsupported or malformed definitions: %#v", got)
	}
}
