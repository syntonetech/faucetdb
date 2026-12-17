package config

import "errors"

// ErrNotFound is returned when a requested resource does not exist in the store.
var ErrNotFound = errors.New("not found")

// ErrRoleMustBeInactive marks a refusal to permanently remove an active role.
var ErrRoleMustBeInactive = errors.New("role must be inactive before permanent deletion")

// ErrRoleHasAPIKeys marks a refusal to remove a role that still has key records.
var ErrRoleHasAPIKeys = errors.New("role still has associated API keys")

// ErrAPIKeyMustBeRevoked marks a refusal to permanently remove an active key.
var ErrAPIKeyMustBeRevoked = errors.New("API key must be revoked before permanent deletion")

// ErrDeletionActorRequired prevents permanent deletion from producing audit
// records without an authenticated administrator identity.
var ErrDeletionActorRequired = errors.New("administrator actor is required for permanent deletion")

// ErrRoleRevisionConflict prevents a stale role editor from replacing a newer
// saved policy.
var ErrRoleRevisionConflict = errors.New("role was changed by another administrator")

// ErrAPIKeyRoleConflict prevents a stale API-key editor from overwriting a
// newer role assignment.
var ErrAPIKeyRoleConflict = errors.New("API key role was changed by another administrator")
