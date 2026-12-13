package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/0x2E/fusion/internal/filter"
	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
	"github.com/gin-gonic/gin"
)

// filterPreviewItemLimit caps each preview list. The totals still count every
// stored item in scope; only the rendered rows are bounded.
const filterPreviewItemLimit = 50

type filterRuleRequest struct {
	FeedID  *int64 `json:"feed_id"`
	GroupID *int64 `json:"group_id"`
	Mode    string `json:"mode"`
	Pattern string `json:"pattern"`
	Action  string `json:"action"`
}

func (h *Handler) listFilterRules(c *gin.Context) {
	rules, err := h.store.ListFilterRules()
	if err != nil {
		internalError(c, err, "list filter rules")
		return
	}

	listResponse(c, rules, len(rules))
}

func (h *Handler) createFilterRule(c *gin.Context) {
	rule, ok := h.bindFilterRuleRequest(c)
	if !ok {
		return
	}

	created, err := h.store.CreateFilterRule(rule.FeedID, rule.GroupID, rule.Mode, rule.Pattern, rule.Action)
	if err != nil {
		internalError(c, err, "create filter rule")
		return
	}

	dataResponse(c, created)
}

func (h *Handler) updateFilterRule(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		badRequestError(c, "invalid id")
		return
	}

	rule, ok := h.bindFilterRuleRequest(c)
	if !ok {
		return
	}

	updated, err := h.store.UpdateFilterRule(id, rule.FeedID, rule.GroupID, rule.Mode, rule.Pattern, rule.Action)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "filter rule")
			return
		}
		internalError(c, err, "update filter rule")
		return
	}

	dataResponse(c, updated)
}

func (h *Handler) deleteFilterRule(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		badRequestError(c, "invalid id")
		return
	}

	if err := h.store.DeleteFilterRule(id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "filter rule")
			return
		}
		internalError(c, err, "delete filter rule")
		return
	}

	c.Status(http.StatusNoContent)
}

func (h *Handler) previewFilterRule(c *gin.Context) {
	rule, ok := h.bindFilterRuleRequest(c)
	if !ok {
		return
	}

	compiled, err := filter.Compile(rule)
	if err != nil {
		badRequestError(c, err.Error())
		return
	}

	preview := newFilterPreview()
	err = h.store.ForEachFilterScopeItem(rule.FeedID, rule.GroupID, func(item *store.FilterScopeItem) error {
		addFilterPreviewItem(preview, compiled, item)
		return nil
	})
	if err != nil {
		internalError(c, err, "list items for filter preview")
		return
	}

	dataResponse(c, preview)
}

func (h *Handler) applyFilterRule(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		badRequestError(c, "invalid id")
		return
	}

	rule, err := h.store.GetFilterRule(id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "filter rule")
			return
		}
		internalError(c, err, "get filter rule")
		return
	}

	// Applying a drop rule would be an irreversible bulk delete, so it is not
	// offered; drop intentionally only affects newly arrived articles.
	if rule.Action == filter.ActionDrop {
		badRequestError(c, "drop rules apply to new articles only")
		return
	}

	compiled, err := filter.Compile(rule)
	if err != nil {
		internalError(c, err, "compile filter rule")
		return
	}

	// Apply only needs the ids of the items it would change; the stream keeps
	// the payload out of memory while the scope is scanned.
	ids := []int64{}
	err = h.store.ForEachFilterScopeItem(rule.FeedID, rule.GroupID, func(item *store.FilterScopeItem) error {
		if !filter.Hits(*compiled, item.Title) {
			return nil
		}
		if filterRuleWouldChange(rule.Action, item) {
			ids = append(ids, item.ID)
		}
		return nil
	})
	if err != nil {
		internalError(c, err, "list items for filter apply")
		return
	}

	var changed int64
	switch rule.Action {
	case filter.ActionRead:
		changed, err = h.store.ApplyFilterRuleRead(ids)
	case filter.ActionBookmark:
		changed, err = h.store.ApplyFilterRuleBookmark(ids)
	}
	if err != nil {
		internalError(c, err, "apply filter rule")
		return
	}

	dataResponse(c, &model.FilterRuleApplyResult{Changed: changed})
}

// bindFilterRuleRequest decodes, validates and resolves a rule body into a
// model.FilterRule. It writes the error response itself and returns false on
// any failure.
func (h *Handler) bindFilterRuleRequest(c *gin.Context) (*model.FilterRule, bool) {
	var req filterRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		badRequestError(c, "invalid request")
		return nil, false
	}

	pattern, err := filter.ValidatePattern(req.Pattern)
	if err != nil {
		badRequestError(c, err.Error())
		return nil, false
	}
	if err := filter.ValidateMode(req.Mode); err != nil {
		badRequestError(c, err.Error())
		return nil, false
	}
	if err := filter.ValidateAction(req.Action); err != nil {
		badRequestError(c, err.Error())
		return nil, false
	}
	if req.FeedID != nil && req.GroupID != nil {
		badRequestError(c, "only one of feed_id and group_id may be set")
		return nil, false
	}

	if req.FeedID != nil {
		if _, err := h.store.GetFeed(*req.FeedID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				badRequestError(c, "feed not found")
				return nil, false
			}
			internalError(c, err, "get feed for filter rule")
			return nil, false
		}
	}
	if req.GroupID != nil {
		if _, err := h.store.GetGroup(*req.GroupID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				badRequestError(c, "group not found")
				return nil, false
			}
			internalError(c, err, "get group for filter rule")
			return nil, false
		}
	}

	return &model.FilterRule{
		FeedID:  req.FeedID,
		GroupID: req.GroupID,
		Mode:    req.Mode,
		Pattern: pattern,
		Action:  req.Action,
	}, true
}

func newFilterPreview() *model.FilterRulePreview {
	return &model.FilterRulePreview{
		Matched:   []*model.FilterPreviewItem{},
		Unmatched: []*model.FilterPreviewItem{},
	}
}

// addFilterPreviewItem folds one scope item into the preview. The store streams
// items most recent first, so the first page of each side is also the most
// recent page.
func addFilterPreviewItem(preview *model.FilterRulePreview, rule *filter.Rule, item *store.FilterScopeItem) {
	hit := filter.Hits(*rule, item.Title)
	if hit {
		preview.MatchedTotal++
	} else {
		preview.UnmatchedTotal++
	}

	if hit && filterRuleWouldChange(rule.Action, item) {
		preview.Changed++
	}

	target := &preview.Unmatched
	if hit {
		target = &preview.Matched
	}
	if len(*target) >= filterPreviewItemLimit {
		return
	}
	*target = append(*target, &model.FilterPreviewItem{
		ID:      item.ID,
		FeedID:  item.FeedID,
		Title:   item.Title,
		PubDate: item.PubDate,
		Unread:  item.Unread,
	})
}

// filterRuleWouldChange reports whether applying the action would alter the
// item. Drop never touches stored items, hence zero for that action.
func filterRuleWouldChange(action string, item *store.FilterScopeItem) bool {
	switch action {
	case filter.ActionRead:
		return item.Unread
	case filter.ActionBookmark:
		return !item.Bookmarked
	default:
		return false
	}
}
