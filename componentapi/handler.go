package componentapi

import (
	"net/http"

	"github.com/AviaryDevs/solovey-backend/actions"
	backendaudit "github.com/AviaryDevs/solovey-backend/audit"
	"github.com/AviaryDevs/solovey-backend/componentview"
	"github.com/AviaryDevs/solovey-backend/security/uuid"
	"github.com/AviaryDevs/solovey-host/componenthost/manifest"
	"github.com/AviaryDevs/solovey-host/operationref"
	"github.com/gin-gonic/gin"
)

type ComponentCatalog interface {
	Inventory() (componentview.Inventory, error)
}

type ComponentManager interface {
	Enable(componentview.OperationContext, string) (componentview.ComponentStatus, error)
	Disable(componentview.OperationContext, string) (componentview.ComponentStatus, error)
	Install(componentview.OperationContext, string) (componentview.ComponentStatus, error)
	Remove(componentview.OperationContext, string) (componentview.ComponentStatus, error)
}

type Deps struct {
	Components       ComponentCatalog
	ComponentManager ComponentManager

	LoginUser     func(*gin.Context) string
	RemoteIP      func(*gin.Context) string
	Hostname      func(*gin.Context) string
	RequireScope  func(*gin.Context, string, ...string) bool
	RequireStepUp func(*gin.Context, string, string) bool
	ActionPolicy  func(*gin.Context) actions.Authorizer
	Audit         func(*gin.Context, string, string, string, string, map[string]any)
	JSONObj       func(*gin.Context, any, error)
	JSONMsg       func(*gin.Context, string, error)
}

type Handler struct{ deps Deps }

func RegisterRoutes(group *gin.RouterGroup, deps Deps) {
	handler := Handler{deps: deps}
	routes := group.Group("/update")
	if deps.Components != nil {
		routes.GET("/components", handler.components)
	}
	if deps.ComponentManager != nil {
		routes.POST("/components/:id/enable", handler.componentEnable)
		routes.POST("/components/:id/disable", handler.componentDisable)
		routes.POST("/components/:id/install", handler.componentInstall)
		routes.POST("/components/:id/remove", handler.componentRemove)
	}
}

func (h Handler) components(context *gin.Context) {
	if !h.requireComponentUpdateScope(context) || !h.requireComponentDependencies(context, false) {
		return
	}
	inventory, err := h.deps.Components.Inventory()
	h.deps.JSONObj(context, inventory, err)
}

func (h Handler) componentEnable(context *gin.Context) {
	h.componentSetEnabled(context, true)
}

func (h Handler) componentDisable(context *gin.Context) {
	h.componentSetEnabled(context, false)
}

func (h Handler) componentSetEnabled(context *gin.Context, enabled bool) {
	if !h.requireComponentUpdateScope(context) || !h.requireComponentDependencies(context, true) {
		return
	}
	id, ok := h.validComponentID(context)
	if !ok {
		return
	}
	var (
		status componentview.ComponentStatus
		err    error
	)
	if enabled {
		status, err = h.deps.ComponentManager.Enable(h.componentOperationContext(context), id)
	} else {
		status, err = h.deps.ComponentManager.Disable(h.componentOperationContext(context), id)
	}
	if err != nil {
		context.AbortWithStatusJSON(http.StatusConflict, gin.H{"success": false, "msg": "component state change rejected"})
		return
	}
	h.deps.Audit(context, h.deps.LoginUser(context), "component_enabled_changed", "component", backendaudit.SeverityInfo, map[string]any{
		"component": id,
		"enabled":   enabled,
	})
	h.deps.JSONObj(context, status, nil)
}

func (h Handler) componentInstall(context *gin.Context) {
	if !h.requireComponentUpdateScope(context) || !h.requireComponentDependencies(context, true) {
		return
	}
	id, ok := h.validComponentID(context)
	if !ok {
		return
	}
	status, err := h.deps.ComponentManager.Install(h.componentOperationContext(context), id)
	if err != nil {
		h.deps.JSONMsg(context, "", err)
		return
	}
	h.deps.Audit(context, h.deps.LoginUser(context), "component_installed_changed", "component", backendaudit.SeverityWarn, map[string]any{
		"component": id,
		"installed": true,
	})
	h.deps.JSONObj(context, status, nil)
}

func (h Handler) componentRemove(context *gin.Context) {
	if !h.requireComponentUpdateScope(context) || !h.requireComponentDependencies(context, true) {
		return
	}
	id, ok := h.validComponentID(context)
	if !ok {
		return
	}
	if h.deps.RequireStepUp == nil || h.deps.ActionPolicy == nil {
		context.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "msg": "component step-up boundary unavailable"})
		return
	}
	operationID, err := uuid.RandomUUID()
	if err != nil {
		h.deps.JSONMsg(context, "", err)
		return
	}
	invocation := actions.RemoveComponent(operationref.NewReference("component-lifecycle", "component:"+id, "component-remove:"+operationID),
		actions.ComponentRemoveInput{ComponentID: id})
	operation := h.componentOperationContext(context)
	if _, err := actions.Require(operation.RequestContext, invocation, h.deps.ActionPolicy(context)); err != nil {
		if !context.IsAborted() {
			context.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "msg": "semantic action denied"})
		}
		return
	}
	status, err := h.deps.ComponentManager.Remove(operation, id)
	if err != nil {
		if context.IsAborted() {
			return
		}
		h.deps.JSONMsg(context, "", err)
		return
	}
	h.deps.Audit(context, h.deps.LoginUser(context), "component_installed_changed", "component", backendaudit.SeverityWarn, map[string]any{
		"actionId": invocation.ID, "inputDigest": invocation.InputDigest,
		"correlation": invocation.Reference.Correlation(),
		"component":   id,
		"installed":   false,
	})
	h.deps.JSONObj(context, status, nil)
}

func (h Handler) requireComponentUpdateScope(context *gin.Context) bool {
	if h.deps.RequireScope == nil {
		context.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "msg": "component authorization boundary unavailable"})
		return false
	}
	return h.deps.RequireScope(context, "update", "admin", "update")
}

func (h Handler) requireComponentDependencies(context *gin.Context, mutation bool) bool {
	available := h.deps.Components != nil && h.deps.JSONObj != nil
	if mutation {
		available = h.deps.ComponentManager != nil && h.deps.LoginUser != nil && h.deps.RemoteIP != nil &&
			h.deps.Audit != nil && h.deps.JSONObj != nil && h.deps.JSONMsg != nil
	}
	if available {
		return true
	}
	context.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"success": false, "msg": "component management is unavailable"})
	return false
}

func (h Handler) validComponentID(context *gin.Context) (string, bool) {
	id := context.Param("id")
	if id == "panel-update-ui" {
		context.AbortWithStatusJSON(http.StatusConflict, gin.H{"success": false, "msg": "Panel Update is built in and cannot be managed as a component"})
		return "", false
	}
	if err := manifest.ValidateID(id); err != nil {
		h.deps.JSONMsg(context, "", err)
		return "", false
	}
	return id, true
}

func (h Handler) componentOperationContext(context *gin.Context) componentview.OperationContext {
	actor := ""
	if h.deps.LoginUser != nil {
		actor = h.deps.LoginUser(context)
	}
	hostname := ""
	if h.deps.Hostname != nil {
		hostname = h.deps.Hostname(context)
	}
	return componentview.OperationContext{
		RequestContext: context.Request.Context(),
		Actor:          actor,
		Hostname:       hostname,
	}
}
