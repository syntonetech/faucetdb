# Faucet v0.1.15-syntone.6.7-rc2

## Permission management UI

- Uses the shared Permission Catalog mapping service for the permission matrix, business permission comparison, underlying rule list, and permission preview.
- Completes Chinese and English category labels, permission names, descriptions, comparison statuses, and safe fallbacks so missing catalog entries never expose translation keys.
- Separates recognized editable rules, recognized read-only rules, and unknown custom rules. Unknown rules remain unchanged until an explicit confirmed edit; read-only rules have no edit or remove control.
- Compares effective permission rules by data source and scope, including unknown/custom rules and raw rule differences.
- Shows business permission previews by data source and category, with raw paths and rule identifiers under collapsed advanced details.
- Adds catalog metadata completeness checks, locale checks, unit tests, and Playwright coverage.

## Authorization and compatibility

This candidate changes permission administration display, explanation, comparison, and maintainability. It does not change underlying authorization behavior, role copy/template semantics, API Key role update behavior, or REST/MCP permission enforcement.

This is a review candidate, not a formal release. It is not approved for production deployment. See `UPGRADE-AND-ROLLBACK.md` before using it with persistent data.
