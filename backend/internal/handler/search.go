package handler

import (
	"strings"

	"github.com/gin-gonic/gin"
)

func (h *Handler) search(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if q == "" {
		badRequestError(c, "q parameter is required")
		return
	}

	limit, err := parseListLimit(c, 10)
	if err != nil {
		badRequestError(c, err.Error())
		return
	}

	feeds, err := h.store.SearchFeeds(q)
	if err != nil {
		internalError(c, err, "search feeds")
		return
	}

	items, err := h.store.SearchItems(q, limit)
	if err != nil {
		internalError(c, err, "search items")
		return
	}

	dataResponse(c, gin.H{
		"feeds": feeds,
		"items": items,
	})
}
