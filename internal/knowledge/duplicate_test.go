package knowledge

import "testing"

func TestDuplicateFingerprintIgnoresNaturalKeyOnly(t *testing.T) {
	item := ExchangeItem{Key: "first", Kind: "A", Locale: "zh-CN", Title: "业务含义", PayloadSchemaVersion: SchemaVersion, Payload: map[string]any{"purpose": "说明"}}
	first, err := DuplicateFingerprint(item)
	if err != nil {
		t.Fatal(err)
	}
	item.Key = "second"
	second, err := DuplicateFingerprint(item)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("natural key should not affect duplicate fingerprint")
	}
	item.Title = "不同含义"
	third, err := DuplicateFingerprint(item)
	if err != nil {
		t.Fatal(err)
	}
	if third == first {
		t.Fatal("knowledge content changes should affect duplicate fingerprint")
	}
}
