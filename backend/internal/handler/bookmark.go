package handler

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/0x2E/fusion/internal/store"
	"github.com/gin-gonic/gin"
)

type createBookmarkRequest struct {
	ItemID   *int64 `json:"item_id"`
	Link     string `json:"link"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	PubDate  int64  `json:"pub_date"`
	FeedName string `json:"feed_name"`
}

func (h *Handler) listBookmarks(c *gin.Context) {
	params := store.ListBookmarksParams{}

	feedID, err := parseOptionalQueryInt64(c, "feed_id")
	if err != nil {
		badRequestError(c, err.Error())
		return
	}
	params.FeedID = feedID

	groupID, err := parseOptionalQueryInt64(c, "group_id")
	if err != nil {
		badRequestError(c, err.Error())
		return
	}
	params.GroupID = groupID

	limit, err := parseListLimit(c, 50)
	if err != nil {
		badRequestError(c, err.Error())
		return
	}
	params.Limit = limit

	beforeCreatedAt, beforeID, err := parseBeforeQuery(c)
	if err != nil {
		badRequestError(c, err.Error())
		return
	}
	params.BeforeCreatedAt = beforeCreatedAt
	params.BeforeID = beforeID

	sortAsc, err := parseSortAsc(c)
	if err != nil {
		badRequestError(c, "invalid direction")
		return
	}
	params.SortAsc = sortAsc

	bookmarks, err := h.store.ListBookmarks(params)
	if err != nil {
		internalError(c, err, "list bookmarks")
		return
	}

	total, err := h.store.CountBookmarks(params)
	if err != nil {
		internalError(c, err, "count bookmarks")
		return
	}

	// A non-null next_cursor signals the client may request another full page.
	var nextCursor *string
	if params.Limit > 0 && len(bookmarks) >= params.Limit {
		last := bookmarks[len(bookmarks)-1]
		nc := fmt.Sprintf("%d_%d", last.CreatedAt, last.ID)
		nextCursor = &nc
	}
	paginatedListResponse(c, bookmarks, total, nextCursor)
}

func (h *Handler) getBookmark(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		badRequestError(c, "invalid id")
		return
	}

	bookmark, err := h.store.GetBookmark(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "bookmark")
			return
		}
		internalError(c, err, "get bookmark")
		return
	}

	dataResponse(c, bookmark)
}

func (h *Handler) createBookmark(c *gin.Context) {
	var req createBookmarkRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	var link, title, content, feedName string
	var feedID *int64
	var pubDate int64

	// If item_id provided, auto-fill bookmark fields from item
	if req.ItemID != nil {
		item, err := h.store.GetItem(*req.ItemID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				notFoundError(c, "item")
				return
			}
			internalError(c, err, "get item for bookmark")
			return
		}

		feed, err := h.store.GetFeed(item.FeedID)
		if err != nil {
			internalError(c, err, "get feed for bookmark")
			return
		}

		link = item.Link
		title = item.Title
		content = item.Content
		pubDate = item.PubDate
		feedName = feed.Name
		feedID = &item.FeedID
	} else {
		if req.Link == "" || req.Title == "" || req.Content == "" || req.FeedName == "" {
			badRequestError(c, "missing required fields")
			return
		}
		link = req.Link
		title = req.Title
		content = req.Content
		pubDate = req.PubDate
		feedName = req.FeedName
	}

	// A shared non-empty link is the same article, so return the existing
	// snapshot unchanged instead of failing on the unique link constraint.
	bookmark, err := h.store.FindBookmarkForItem(req.ItemID, link)
	if err == nil {
		dataResponse(c, bookmark)
		return
	}
	if !errors.Is(err, store.ErrNotFound) {
		internalError(c, err, "find bookmark")
		return
	}

	bookmark, err = h.store.CreateBookmark(req.ItemID, feedID, link, title, content, pubDate, feedName)
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			existing, findErr := h.store.FindBookmarkForItem(req.ItemID, link)
			if findErr == nil {
				dataResponse(c, existing)
				return
			}
			if !errors.Is(findErr, store.ErrNotFound) {
				internalError(c, findErr, "find existing bookmark")
				return
			}
		}
		internalError(c, err, "create bookmark")
		return
	}

	dataResponse(c, bookmark)
}

func (h *Handler) deleteBookmark(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		badRequestError(c, "invalid id")
		return
	}

	if err := h.store.DeleteBookmark(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "bookmark")
			return
		}
		internalError(c, err, "delete bookmark")
		return
	}

	c.Status(http.StatusNoContent)
}
