package cloudprovider

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"rawcraft-monitor/backend/internal/shared"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) RegisterRoutes(v1 *gin.RouterGroup) {
	group := v1.Group("/cloud-providers")
	group.Use(shared.JWTAuthMiddleware())
	{
		group.GET("", h.ListProviders)
		group.GET("/:id", h.GetProvider)
		group.GET("/:id/snapshots", h.ListSnapshots)
		group.POST("/:id/refresh", h.RefreshProvider)

		adminOnly := group.Group("")
		adminOnly.Use(shared.RequireAdminMiddleware())
		{
			adminOnly.POST("", h.CreateProvider)
			adminOnly.PUT("/:id", h.UpdateProvider)
			adminOnly.DELETE("/:id", h.DeleteProvider)
		}
	}
}

func (h *Handler) ListProviders(c *gin.Context) {
	userID, _ := shared.GetAuthUserID(c)
	role := shared.GetAuthUserRole(c)

	list, err := h.service.ListAuthorized(c.Request.Context(), userID, role)
	if err != nil {
		shared.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Error llistant els proveïdors cloud")
		return
	}
	c.JSON(http.StatusOK, list)
}

func (h *Handler) GetProvider(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
		return
	}

	userID, _ := shared.GetAuthUserID(c)
	role := shared.GetAuthUserRole(c)

	p, allowed, err := h.service.GetAuthorized(c.Request.Context(), userID, role, id)
	if err != nil {
		if errors.Is(err, ErrProviderNotFound) {
			shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
			return
		}
		shared.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Error consultant el proveïdor cloud")
		return
	}
	if !allowed {
		shared.RespondError(c, http.StatusForbidden, "FORBIDDEN", "Sense permís per a aquest proveïdor cloud")
		return
	}

	c.JSON(http.StatusOK, p)
}

func (h *Handler) ListSnapshots(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
		return
	}

	limit := 30
	if lStr := c.Query("limit"); lStr != "" {
		if l, convErr := strconv.Atoi(lStr); convErr == nil {
			limit = l
		}
	}

	userID, _ := shared.GetAuthUserID(c)
	role := shared.GetAuthUserRole(c)

	snaps, allowed, err := h.service.ListSnapshotsAuthorized(c.Request.Context(), userID, role, id, limit)
	if err != nil {
		if errors.Is(err, ErrProviderNotFound) {
			shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
			return
		}
		shared.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Error consultant l'històric de consum")
		return
	}
	if !allowed {
		shared.RespondError(c, http.StatusForbidden, "FORBIDDEN", "Sense permís per a aquest proveïdor cloud")
		return
	}

	c.JSON(http.StatusOK, snaps)
}

func (h *Handler) RefreshProvider(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
		return
	}

	userID, _ := shared.GetAuthUserID(c)
	role := shared.GetAuthUserRole(c)

	p, allowed, err := h.service.RefreshAuthorized(c.Request.Context(), userID, role, id)
	if err != nil && !allowed {
		if errors.Is(err, ErrProviderNotFound) {
			shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
			return
		}
		shared.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	if !allowed {
		shared.RespondError(c, http.StatusForbidden, "FORBIDDEN", "Sense permís per a aquest proveïdor cloud")
		return
	}
	if p == nil && err != nil {
		shared.RespondError(c, http.StatusBadGateway, "CLOUD_API_ERROR", err.Error())
		return
	}

	c.JSON(http.StatusOK, p)
}

func (h *Handler) CreateProvider(c *gin.Context) {
	var req CreateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		shared.RespondError(c, http.StatusBadRequest, "INVALID_PAYLOAD", "Payload invàlid")
		return
	}

	p, err := h.service.Create(c.Request.Context(), req)
	if err != nil {
		if errors.Is(err, ErrInvalidProviderOp) {
			shared.RespondError(c, http.StatusBadRequest, "INVALID_OPERATION", err.Error())
			return
		}
		shared.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Error creant el proveïdor cloud")
		return
	}

	c.JSON(http.StatusCreated, p)
}

func (h *Handler) UpdateProvider(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
		return
	}

	var req UpdateProviderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		shared.RespondError(c, http.StatusBadRequest, "INVALID_PAYLOAD", "Payload invàlid")
		return
	}

	p, err := h.service.Update(c.Request.Context(), id, req)
	if err != nil {
		if errors.Is(err, ErrProviderNotFound) {
			shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
			return
		}
		if errors.Is(err, ErrInvalidProviderOp) {
			shared.RespondError(c, http.StatusBadRequest, "INVALID_OPERATION", err.Error())
			return
		}
		shared.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Error actualitzant el proveïdor cloud")
		return
	}

	c.JSON(http.StatusOK, p)
}

func (h *Handler) DeleteProvider(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
		return
	}

	confirmed := c.Query("confirm") == "true"
	if err := h.service.Delete(c.Request.Context(), id, confirmed); err != nil {
		if errors.Is(err, ErrProviderNotFound) {
			shared.RespondError(c, http.StatusNotFound, "NOT_FOUND", "Proveïdor cloud no trobat")
			return
		}
		if errors.Is(err, ErrInvalidProviderOp) {
			shared.RespondError(c, http.StatusBadRequest, "CONFIRMATION_REQUIRED", err.Error())
			return
		}
		shared.RespondError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Error eliminant el proveïdor cloud")
		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
