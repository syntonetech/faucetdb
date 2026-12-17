package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/faucetdb/faucet/internal/config"
	"github.com/faucetdb/faucet/internal/model"
	"github.com/faucetdb/faucet/internal/query"
	"github.com/faucetdb/faucet/internal/rbac"
	"github.com/faucetdb/faucet/internal/service"
)

// AuthPrincipalKey is the context key for the authenticated principal.
// It is shared with the rbac package so that non-HTTP consumers (the MCP
// server) can read the same principal.
const AuthPrincipalKey = rbac.PrincipalContextKey

// Principal represents the authenticated identity making the request.
type Principal = rbac.Principal

// Authenticate returns an HTTP middleware that validates the request's
// authentication credentials. It supports two methods:
//
//  1. API key via the X-API-Key header (for service consumers)
//  2. JWT Bearer token via the Authorization header (for admin users)
//
// On success, a Principal is attached to the request context. On failure,
// a 401 JSON error response is returned.
func Authenticate(authSvc *service.AuthService) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var principal *Principal

			// Try API key first
			apiKey := r.Header.Get("X-API-Key")
			if apiKey != "" {
				p, err := authSvc.ValidateAPIKey(r.Context(), apiKey)
				if err != nil {
					writeAuthError(w, http.StatusUnauthorized, "Invalid API key", nil)
					return
				}
				principal = &Principal{
					Type:                 rbac.PrincipalAPIKey,
					KeyID:                p.KeyID,
					RoleID:               p.RoleID,
					ResolveCurrentAPIKey: true,
				}
			}

			// Try JWT Bearer token
			if principal == nil {
				authHeader := r.Header.Get("Authorization")
				if strings.HasPrefix(authHeader, "Bearer ") {
					token := strings.TrimPrefix(authHeader, "Bearer ")
					p, err := authSvc.ValidateJWT(r.Context(), token)
					if err != nil {
						writeAuthError(w, http.StatusUnauthorized, "Invalid token", nil)
						return
					}
					principal = &Principal{
						Type:    rbac.PrincipalAdmin,
						AdminID: p.AdminID,
						IsAdmin: true,
					}
				}
			}

			if principal == nil {
				writeAuthError(w, http.StatusUnauthorized,
					"Authentication required. Provide X-API-Key header or Bearer token.", nil)
				return
			}

			ctx := rbac.WithPrincipal(r.Context(), principal)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// AuthenticateMCPAPIKey authenticates a public MCP request using exactly one
// X-API-Key value. Administrator JWTs and mixed credentials are never valid
// on the MCP endpoint; management routes continue to use Authenticate.
func AuthenticateMCPAPIKey(authSvc *service.AuthService, logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			keys := r.Header.Values("X-API-Key")
			if len(keys) != 1 || strings.TrimSpace(keys[0]) == "" || keys[0] != strings.TrimSpace(keys[0]) || len(r.Header.Values("Authorization")) != 0 {
				logMCPAuth(logger, r, 0, 0, false, "missing_or_conflicting_credentials")
				writeAuthError(w, http.StatusUnauthorized, "A single X-API-Key credential is required", nil)
				return
			}

			validated, err := authSvc.ValidateAPIKey(r.Context(), keys[0])
			if err != nil {
				logMCPAuth(logger, r, 0, 0, false, "invalid_api_key")
				writeAuthError(w, http.StatusUnauthorized, "Invalid API key", nil)
				return
			}

			principal := &Principal{Type: rbac.PrincipalAPIKey, KeyID: validated.KeyID, RoleID: validated.RoleID, ResolveCurrentAPIKey: true}
			logMCPAuth(logger, r, principal.KeyID, principal.RoleID, true, "authenticated")
			ctx := rbac.WithPrincipal(r.Context(), principal)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func logMCPAuth(logger *slog.Logger, r *http.Request, keyID, roleID int64, allowed bool, reason string) {
	if logger == nil {
		return
	}
	logger.InfoContext(r.Context(), "mcp_security",
		"event", "authentication",
		"request_id", GetRequestID(r.Context()),
		"key_id", keyID,
		"role_id", roleID,
		"method", r.Method,
		"allowed", allowed,
		"reason", reason,
	)
}

// RequireAdmin returns an HTTP middleware that enforces admin-level access.
// It must be used after Authenticate in the middleware chain.
func RequireAdmin() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal := GetPrincipal(r.Context())
			if principal == nil || !principal.IsAdmin {
				writeAuthError(w, http.StatusForbidden, "Admin access required", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RequireAccess returns an HTTP middleware that enforces the role-based
// access rules (service, component, verb_mask) bound to an API key.
//
// It must be mounted inside the "/{serviceName}" route group, after
// Authenticate: the service name is read from the route parameter and the
// component (e.g. "_table/customers") from the remaining route path.
// Admin principals bypass the check. Requests are refused with 403 when the
// role is missing, inactive, has no matching rule, or the rule's verb_mask
// does not include the request method.
func RequireAccess(enforcer *rbac.Enforcer, stores ...*config.Store) func(http.Handler) http.Handler {
	var store *config.Store
	if len(stores) > 0 {
		store = stores[0]
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal := GetPrincipal(r.Context())
			if principal == nil {
				writeAuthError(w, http.StatusUnauthorized,
					"Authentication required. Provide X-API-Key header or Bearer token.", nil)
				return
			}
			serviceName := chi.URLParam(r, "serviceName")
			component := routeComponent(r)
			if store != nil {
				canonical, changed, err := canonicalizeRouteObject(r, store, enforcer, principal, serviceName, component)
				if errors.Is(err, rbac.ErrForbidden) {
					writeAuthError(w, http.StatusForbidden, "Access denied", nil)
					return
				}
				if err != nil {
					writeAuthError(w, http.StatusBadRequest, "Invalid table name", nil)
					return
				}
				if changed {
					component = canonical
				}
			}
			if principal.IsAdmin {
				next.ServeHTTP(w, r)
				return
			}
			verb, ok := rbac.VerbFromMethod(r.Method)
			if !ok {
				writeAuthError(w, http.StatusForbidden, "Method not permitted: "+r.Method, nil)
				return
			}

			if err := enforcer.Authorize(r.Context(), principal, serviceName, component, verb); err != nil {
				var d *rbac.Denial
				if errors.As(err, &d) {
					writeAuthError(w, http.StatusForbidden, d.Reason, d.Context())
					return
				}
				// Fail closed on unexpected errors (e.g. config store failure).
				writeAuthError(w, http.StatusInternalServerError, "Authorization check failed", nil)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// canonicalizeRouteObject maps an explicitly configured default schema to the
// short object identity used by legacy REST routes and RBAC rules. It runs only
// for SQL Server and PostgreSQL and only after service-level visibility.
func canonicalizeRouteObject(r *http.Request, store *config.Store, enforcer *rbac.Enforcer, principal *Principal, serviceName, component string) (string, bool, error) {
	prefix, objectName, found := strings.Cut(component, "/")
	if !found || (prefix != "_table" && prefix != "_schema") || !strings.Contains(objectName, ".") {
		return component, false, nil
	}
	if !principal.IsAdmin {
		role, err := enforcer.Role(r.Context(), principal)
		if err != nil || !rbac.CanAccessService(role.Access, serviceName) {
			return "", false, rbac.ErrForbidden
		}
	}
	svc, err := store.GetServiceByName(r.Context(), serviceName)
	if err != nil {
		return "", false, err
	}
	canonical, err := query.NormalizeSchemaTableName(objectName, svc.Driver, svc.Schema)
	if err != nil {
		return "", false, err
	}
	return prefix + "/" + canonical, true, nil
}

// ReadOnlyGuard returns an HTTP middleware that rejects every non-GET/HEAD
// request to a service flagged read_only, regardless of the principal's
// role. It must be mounted inside the "/{serviceName}" route group.
func ReadOnlyGuard(store *config.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead {
				next.ServeHTTP(w, r)
				return
			}
			serviceName := chi.URLParam(r, "serviceName")
			svc, err := store.GetServiceByName(r.Context(), serviceName)
			switch {
			case err == nil && svc.ReadOnly:
				writeAuthError(w, http.StatusForbidden,
					"Service "+serviceName+" is read-only; "+r.Method+" is not permitted",
					map[string]interface{}{"service": serviceName, "verb": r.Method})
				return
			case err != nil && !errors.Is(err, config.ErrNotFound):
				// Fail closed: if the config store cannot be read we cannot
				// prove the service is writable.
				writeAuthError(w, http.StatusInternalServerError, "Authorization check failed", nil)
				return
			}
			// Unknown services fall through to the handler, which returns 404.
			next.ServeHTTP(w, r)
		})
	}
}

// routeComponent derives the RBAC component ("_table/customers", "_schema",
// ...) from the part of the URL that follows "/{serviceName}".
func routeComponent(r *http.Request) string {
	p := ""
	if rctx := chi.RouteContext(r.Context()); rctx != nil {
		p = rctx.RoutePath
	}
	if p == "" {
		// Fallback for handlers mounted outside a chi sub-router: strip the
		// "/api/v1/{serviceName}" prefix from the request path.
		p = strings.TrimPrefix(r.URL.Path, "/api/v1/"+chi.URLParam(r, "serviceName"))
	}
	if unescaped, err := url.PathUnescape(p); err == nil {
		p = unescaped
	}
	return rbac.NormalizeComponent(p)
}

// GetPrincipal extracts the authenticated principal from the context.
// Returns nil if no principal is present (i.e., unauthenticated request).
func GetPrincipal(ctx context.Context) *Principal {
	return rbac.PrincipalFromContext(ctx)
}

func writeAuthError(w http.ResponseWriter, status int, message string, ctx map[string]interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(model.ErrorResponse{
		Error: model.ErrorDetail{
			Code:    status,
			Message: message,
			Context: ctx,
		},
	})
}
