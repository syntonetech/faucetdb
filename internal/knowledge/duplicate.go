package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// DuplicateFingerprint returns a stable exact-content fingerprint that ignores
// the natural key. It is only a preview signal and never authorizes merging.
func DuplicateFingerprint(item ExchangeItem) (string, error) {
	item.Key = ""
	data, err := json.Marshal(item)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
