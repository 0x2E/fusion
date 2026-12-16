package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/0x2E/fusion/internal/store"
	"github.com/gin-gonic/gin"
)

const maxListLimit = 100
const maxBatchUpdateIDs = 1000

type markItemsReadRequest struct {
	IDs []int64 `json:"ids" binding:"required"`
}

type markReadScopeRequest struct {
	FeedID  *int64 `json:"feed_id"`
	GroupID *int64 `json:"group_id"`
	Starred bool   `json:"starred"`
	Cutoff  *int64 `json:"cutoff"`
}

func (h *Handler) listItems(c *gin.Context) {
	params := store.ListItemsParams{}

	if feedID := c.Query("feed_id"); feedID != "" {
		id, err := strconv.ParseInt(feedID, 10, 64)
		if err != nil {
			badRequestError(c, "invalid feed_id")
			return
		}
		params.FeedID = &id
	}

	if groupID := c.Query("group_id"); groupID != "" {
		id, err := strconv.ParseInt(groupID, 10, 64)
		if err != nil {
			badRequestError(c, "invalid group_id")
			return
		}
		params.GroupID = &id
	}

	if unread := c.Query("unread"); unread != "" {
		val, err := strconv.ParseBool(unread)
		if err != nil {
			badRequestError(c, "invalid unread")
			return
		}
		params.Unread = &val
	}

	if limit := c.Query("limit"); limit != "" {
		val, err := strconv.Atoi(limit)
		if err != nil || val <= 0 {
			badRequestError(c, "invalid limit")
			return
		}
		if val > maxListLimit {
			val = maxListLimit
		}
		params.Limit = val
	} else {
		params.Limit = 10
	}

	if before := c.Query("before"); before != "" {
		pubDate, id, err := parseCursor(before)
		if err != nil {
			badRequestError(c, "invalid before")
			return
		}
		params.BeforePubDate = &pubDate
		params.BeforeID = &id
	}

	if orderBy := c.Query("order_by"); orderBy != "" {
		params.OrderBy = orderBy
	} else {
		params.OrderBy = "pub_date"
	}

	sortAsc, err := parseSortAsc(c)
	if err != nil {
		badRequestError(c, "invalid direction")
		return
	}
	params.SortAsc = sortAsc

	// The cursor is keyed on pub_date, so it is only valid with the default ordering.
	if params.BeforePubDate != nil && params.OrderBy == "created_at" {
		badRequestError(c, "before cursor is only supported with default ordering (pub_date)")
		return
	}

	items, err := h.store.ListItems(params)
	if err != nil {
		internalError(c, err, "list items")
		return
	}

	total, err := h.store.CountItems(params)
	if err != nil {
		internalError(c, err, "count items")
		return
	}

	// A non-null next_cursor signals the client may request another full page.
	var nextCursor *string
	if params.Limit > 0 && len(items) >= params.Limit {
		last := items[len(items)-1]
		nc := fmt.Sprintf("%d_%d", last.PubDate, last.ID)
		nextCursor = &nc
	}
	paginatedListResponse(c, items, total, nextCursor)
}

// parseSortAsc reads the optional direction parameter shared by list endpoints.
// An empty value keeps the newest-first default.
func parseSortAsc(c *gin.Context) (bool, error) {
	switch c.Query("direction") {
	case "", "desc":
		return false, nil
	case "asc":
		return true, nil
	default:
		return false, errors.New("invalid direction")
	}
}

func (h *Handler) getItem(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		badRequestError(c, "invalid id")
		return
	}

	item, err := h.store.GetItem(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "item")
			return
		}
		internalError(c, err, "get item")
		return
	}

	dataResponse(c, item)
}

func (h *Handler) markItemsRead(c *gin.Context) {
	var req markItemsReadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequestError(c, "invalid request")
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > maxBatchUpdateIDs {
		badRequestError(c, "invalid ids")
		return
	}

	if err := h.store.BatchUpdateItemsUnread(req.IDs, false); err != nil {
		internalError(c, err, "mark items as read")
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *Handler) markItemsUnread(c *gin.Context) {
	var req markItemsReadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequestError(c, "invalid request")
		return
	}
	if len(req.IDs) == 0 || len(req.IDs) > maxBatchUpdateIDs {
		badRequestError(c, "invalid ids")
		return
	}

	if err := h.store.BatchUpdateItemsUnread(req.IDs, true); err != nil {
		internalError(c, err, "mark items as unread")
		return
	}

	c.Status(http.StatusNoContent)
}

func parseReadScope(c *gin.Context) (store.ReadScopeParams, error) {
	params := store.ReadScopeParams{}

	if raw := c.Query("feed_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return params, errors.New("invalid feed_id")
		}
		params.FeedID = &id
	}

	if raw := c.Query("group_id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return params, errors.New("invalid group_id")
		}
		params.GroupID = &id
	}

	if params.FeedID != nil && params.GroupID != nil {
		return params, errors.New("only one of feed_id and group_id may be set")
	}

	if raw := c.Query("starred"); raw != "" {
		val, err := strconv.ParseBool(raw)
		if err != nil {
			return params, errors.New("invalid starred")
		}
		params.Starred = val
	}

	return params, nil
}

// validateReadScope rejects unknown scopes so a stale route cannot silently
// mark nothing (or everything) as read. It writes the error response itself.
func (h *Handler) validateReadScope(c *gin.Context, scope store.ReadScopeParams) bool {
	if scope.FeedID != nil {
		if _, err := h.store.GetFeed(*scope.FeedID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				badRequestError(c, "invalid feed_id")
				return false
			}
			internalError(c, err, "get feed for read scope")
			return false
		}
	}

	if scope.GroupID != nil {
		if _, err := h.store.GetGroup(*scope.GroupID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				badRequestError(c, "invalid group_id")
				return false
			}
			internalError(c, err, "get group for read scope")
			return false
		}
	}

	return true
}

func (h *Handler) getReadScopeSummary(c *gin.Context) {
	scope, err := parseReadScope(c)
	if err != nil {
		badRequestError(c, err.Error())
		return
	}
	if !h.validateReadScope(c, scope) {
		return
	}

	summary, err := h.store.GetUnreadScopeSummary(scope)
	if err != nil {
		internalError(c, err, "get unread scope summary")
		return
	}

	dataResponse(c, summary)
}

func (h *Handler) markReadScope(c *gin.Context) {
	var req markReadScopeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequestError(c, "invalid request")
		return
	}
	if req.Cutoff == nil || *req.Cutoff <= 0 {
		badRequestError(c, "invalid cutoff")
		return
	}
	if req.FeedID != nil && *req.FeedID <= 0 {
		badRequestError(c, "invalid feed_id")
		return
	}
	if req.GroupID != nil && *req.GroupID <= 0 {
		badRequestError(c, "invalid group_id")
		return
	}
	if req.FeedID != nil && req.GroupID != nil {
		badRequestError(c, "only one of feed_id and group_id may be set")
		return
	}

	scope := store.ReadScopeParams{
		FeedID:  req.FeedID,
		GroupID: req.GroupID,
		Starred: req.Starred,
	}
	if !h.validateReadScope(c, scope) {
		return
	}

	if err := h.store.MarkReadScopeUpTo(scope, *req.Cutoff); err != nil {
		internalError(c, err, "mark read scope")
		return
	}

	c.Status(http.StatusNoContent)
}
