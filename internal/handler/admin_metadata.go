package handler

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

const maxAdminDescriptionLength = 500
const maxAPIKeyLabelLength = 120

func normalizeAdminDescription(value string) (string, error) {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > maxAdminDescriptionLength {
		return "", fmt.Errorf("description must be %d characters or fewer", maxAdminDescriptionLength)
	}
	return value, nil
}

func normalizeAPIKeyLabel(value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("API key name is required")
	}
	if utf8.RuneCountInString(value) > maxAPIKeyLabelLength {
		return "", fmt.Errorf("API key name must be %d characters or fewer", maxAPIKeyLabelLength)
	}
	return value, nil
}
