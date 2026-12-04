package httpapi

import (
	"github.com/labstack/echo/v5"

	"github.com/manujkathuria/neo-soft/internal/audit"
	"github.com/manujkathuria/neo-soft/internal/auth"
	"github.com/manujkathuria/neo-soft/internal/health"
	"github.com/manujkathuria/neo-soft/internal/memberships"
	"github.com/manujkathuria/neo-soft/internal/rbac"
	"github.com/manujkathuria/neo-soft/internal/tenants"
)

func NewRouter(healthHandler health.Handler, authHandler auth.Handler, sessions auth.SessionHandler, members memberships.Handler, roles rbac.RoleHandler, tenantHandler tenants.Handler, profile auth.ProfileHandler, auditHandler audit.Handler) *echo.Echo {
	router := echo.New()
	router.GET("/healthz", healthHandler.Live)
	router.GET("/readyz", healthHandler.Ready)
	router.POST("/api/v1/auth/tenant/login", authHandler.TenantLogin)
	router.POST("/api/v1/auth/platform/login", authHandler.PlatformLogin)
	router.POST("/api/v1/auth/refresh", sessions.Refresh)
	router.POST("/api/v1/auth/logout", sessions.RequireSession(sessions.Logout))
	router.GET("/api/v1/tenant/memberships", sessions.RequireTenantSession(members.List))
	router.GET("/api/v1/tenant/memberships/:id", sessions.RequireTenantSession(members.Get))
	router.POST("/api/v1/tenant/users", sessions.RequireTenantSession(members.CreateUser))
	router.POST("/api/v1/tenant/memberships", sessions.RequireTenantSession(members.AddExisting))
	router.DELETE("/api/v1/tenant/memberships/:id", sessions.RequireTenantSession(members.Delete))
	router.GET("/api/v1/tenant/permissions", sessions.RequireTenantSession(roles.ListCatalog))
	router.GET("/api/v1/tenant/roles", sessions.RequireTenantSession(roles.ListRoles))
	router.POST("/api/v1/tenant/roles", sessions.RequireTenantSession(roles.CreateRole))
	router.GET("/api/v1/tenant/roles/:id", sessions.RequireTenantSession(roles.GetRole))
	router.PATCH("/api/v1/tenant/roles/:id", sessions.RequireTenantSession(roles.RenameRole))
	router.DELETE("/api/v1/tenant/roles/:id", sessions.RequireTenantSession(roles.DeleteRole))
	router.PUT("/api/v1/tenant/roles/:id/permissions", sessions.RequireTenantSession(roles.ReplacePermissions))
	router.PUT("/api/v1/tenant/memberships/:id/roles", sessions.RequireTenantSession(roles.ReplaceAssignments))
	router.POST("/api/v1/platform/tenants", sessions.RequirePlatformSession(tenantHandler.Create))
	router.GET("/api/v1/platform/tenants", sessions.RequirePlatformSession(tenantHandler.List))
	router.GET("/api/v1/platform/tenants/:id", sessions.RequirePlatformSession(tenantHandler.Get))
	router.PATCH("/api/v1/platform/tenants/:id", sessions.RequirePlatformSession(tenantHandler.Update))
	router.GET("/api/v1/auth/me", sessions.RequireSession(profile.Get))
	router.PATCH("/api/v1/auth/me", sessions.RequireSession(profile.Update))
	router.PUT("/api/v1/auth/me/password", sessions.RequireSession(profile.ChangePassword))
	router.GET("/api/v1/tenant/audit-logs", sessions.RequireTenantSession(auditHandler.List))
	router.GET("/api/v1/platform/audit-logs", sessions.RequirePlatformSession(auditHandler.List))
	return router
}
