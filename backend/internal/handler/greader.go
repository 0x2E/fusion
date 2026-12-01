package handler

// Google Reader API compatibility, letting clients that only speak that
// protocol (NetNewsWire's FreshRSS account, ReadYou, NewsFlash, ...) sync a
// Fusion instance.
//
// Routes (registered in SetupRouter as one wildcard, dispatched by greaderAPI
// on the cleaned action path):
//
//	POST /accounts/ClientLogin              login, returns SID/LSID/Auth
//	GET/POST /reader/api/0/user-info
//	GET/POST /reader/api/0/token
//	GET/POST /reader/api/0/tag/list
//	GET/POST /reader/api/0/subscription/list
//	POST      /reader/api/0/subscription/quickadd
//	POST      /reader/api/0/subscription/edit
//	GET/POST /reader/api/0/unread-count
//	GET/POST /reader/api/0/stream/items/ids
//	GET/POST /reader/api/0/stream/items/contents
//	GET/POST /reader/api/0/stream/contents/<streamId>  path-form contents,
//	                                               same filters as ids
//	POST      /reader/api/0/edit-tag
//	POST      /reader/api/0/mark-all-read
//	POST      /reader/api/0/rename-tag
//	POST      /reader/api/0/disable-tag
//	GET/POST /reader/api/0/preference/list       (empty result, client probes)
//	GET/POST /reader/api/0/preference/stream/list (empty result)
//	GET/POST /reader/api/0/friend/list           (empty result)
//
// Any other /reader/api/0/* path also returns an empty result instead of an
// error: clients probe endpoints Fusion does not implement, and the protocol
// answer is an empty payload, not a failure.
//
// Model mapping (single-user, one folder per feed, like the Fever API):
//
//	group       <-> user/-/label/<name>
//	item read   <-> user/-/state/com.google/read (absent = unread)
//	bookmark    <-> user/-/state/com.google/starred
//
// The sync clock is the item's arrival time (items.created_at), never
// pub_date: a newly fetched article can carry a pub_date far in the past, and
// an incremental ot/it sync must still return it. timestampUsec,
// crawlTimeMsec and mark-all-read ts cutoffs all use that same clock.

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/pkg/httpc"
	"github.com/0x2E/fusion/internal/store"
	"github.com/gin-gonic/gin"
)

const (
	// greaderDefaultPageSize matches the original API default.
	greaderDefaultPageSize = 20
	// greaderMaxPageSize caps n to keep one sync call bounded.
	greaderMaxPageSize = 1000
	// greaderItemIDPrefix is the long-form item id prefix of the protocol.
	greaderItemIDPrefix = "tag:google.com,2005:reader/item/"
	// greaderUsecThreshold: an ot/it/ts value at or above it is assumed to be
	// in microseconds; current unix seconds (~1.7e9) stay far below it.
	greaderUsecThreshold = int64(1e14)
)

// greaderStateTag strips the state prefix: user/-/state/com.google/read -> read.
func greaderStateTag(state string) string {
	const prefix = "user/-/state/com.google/"
	return strings.TrimPrefix(state, prefix)
}

// greaderLabel extracts the folder name from user/-/label/<name>, or "".
func greaderLabel(stream string) string {
	const prefix = "user/-/label/"
	if !strings.HasPrefix(stream, prefix) {
		return ""
	}
	return strings.TrimPrefix(stream, prefix)
}

// greaderFeedIDString extracts the id from feed/<id>, or "" when not a feed stream.
func greaderFeedIDString(stream string) string {
	const prefix = "feed/"
	if !strings.HasPrefix(stream, prefix) {
		return ""
	}
	return strings.TrimPrefix(stream, prefix)
}

func deriveGreaderToken(password string) string {
	sum := sha256.Sum256(append([]byte("fusion-greader\x00"), []byte(password)...))
	return hex.EncodeToString(sum[:])
}

// greaderTokenValue is the stateless token served by ClientLogin and /token:
// derived from the active password, it survives restarts unchanged and stops
// working the moment the password changes.
func (h *Handler) greaderTokenValue() string {
	if h.greaderAllowAnonymous {
		return deriveGreaderToken("")
	}
	return h.greaderAuthExpected
}

// greaderAuthorize is the gate for every /reader/api/0/* request. It mirrors
// the Fever flow: the shared login limiter runs first, then the bearer token
// is checked in constant time; failures feed the limiter.
func (h *Handler) greaderAuthorize(c *gin.Context) bool {
	ip := c.ClientIP()
	allowed, retryAfter := h.limiter.allow(ip, time.Now())
	if !allowed {
		tooManyRequestsError(c, retryAfter)
		return false
	}

	if h.greaderAllowAnonymous {
		return true
	}

	if h.greaderAuthExpected == "" {
		// OIDC-only deployment without a dedicated greader password.
		h.limiter.recordFailure(ip, time.Now())
		unauthorizedError(c)
		return false
	}

	token := ""
	if header := c.GetHeader("Authorization"); strings.HasPrefix(header, "GoogleLogin auth=") {
		token = strings.TrimSpace(strings.TrimPrefix(header, "GoogleLogin auth="))
	}
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(h.greaderAuthExpected)) != 1 {
		h.limiter.recordFailure(ip, time.Now())
		unauthorizedError(c)
		return false
	}
	h.limiter.recordSuccess(ip)

	return true
}

// greaderCheckPassword verifies a ClientLogin attempt. The username is not
// validated: Fusion is single-user and the web login also only asks for a
// password.
func (h *Handler) greaderCheckPassword(password string) bool {
	if h.greaderAllowAnonymous {
		return true
	}
	if h.greaderAuthExpected == "" {
		return false
	}
	return subtle.ConstantTimeCompare(
		[]byte(deriveGreaderToken(password)),
		[]byte(h.greaderAuthExpected),
	) == 1
}

func (h *Handler) greaderClientLogin(c *gin.Context) {
	ip := c.ClientIP()
	allowed, retryAfter := h.limiter.allow(ip, time.Now())
	if !allowed {
		tooManyRequestsError(c, retryAfter)
		return
	}

	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	if !h.greaderCheckPassword(c.Request.Form.Get("Passwd")) {
		h.limiter.recordFailure(ip, time.Now())
		c.String(http.StatusUnauthorized, "Error=BadAuthentication\n")
		return
	}
	h.limiter.recordSuccess(ip)

	token := h.greaderTokenValue()
	c.String(http.StatusOK, "SID=%s\nLSID=%s\nAuth=%s\n", token, token, token)
}

// greaderAPI dispatches one /reader/api/0/* request. The wildcard keeps the
// "not implemented" fallback in one place. Read endpoints accept GET and POST
// alike (some clients POST their parameters); the dispatch is method-blind
// because the token, not the verb, is what authorizes a state change, and
// cross-origin browser writes are already rejected by the CORS middleware.
func (h *Handler) greaderAPI(c *gin.Context) {
	if !h.greaderAuthorize(c) {
		return
	}

	action := strings.Trim(c.Param("action"), "/")

	// Path-form contents: /reader/api/0/stream/contents/<streamId>. Handled
	// before the exact-name switch because the stream id is part of the path.
	if strings.HasPrefix(action, "stream/contents/") {
		h.greaderStreamContentsByPath(c, strings.TrimPrefix(action, "stream/contents/"))
		return
	}

	switch action {
	case "user-info":
		c.JSON(http.StatusOK, gin.H{
			"userId":              "1",
			"userName":            "fusion",
			"userProfileId":       "1",
			"userEmail":           "",
			"isBloggerUser":       false,
			"signupTimeSec":       0,
			"isMultiLoginEnabled": false,
		})
	case "token":
		c.String(http.StatusOK, "T=%s", h.greaderTokenValue())
	case "tag/list":
		h.greaderTagList(c)
	case "subscription/list":
		h.greaderSubscriptionList(c)
	case "subscription/quickadd":
		h.greaderQuickAdd(c)
	case "subscription/edit":
		h.greaderSubscriptionEdit(c)
	case "unread-count":
		h.greaderUnreadCount(c)
	case "stream/items/ids":
		h.greaderStreamItemsIDs(c)
	case "stream/items/contents":
		h.greaderStreamItemsContents(c)
	case "edit-tag":
		h.greaderEditTag(c)
	case "mark-all-read":
		h.greaderMarkAllRead(c)
	case "rename-tag":
		h.greaderRenameTag(c)
	case "disable-tag":
		h.greaderDisableTag(c)
	case "preference/list":
		c.JSON(http.StatusOK, gin.H{"prefs": []any{}})
	case "preference/stream/list":
		c.JSON(http.StatusOK, gin.H{"streamprefs": gin.H{}})
	case "friend/list":
		c.JSON(http.StatusOK, gin.H{"friends": []any{}})
	default:
		c.JSON(http.StatusOK, gin.H{})
	}
}

func (h *Handler) greaderTagList(c *gin.Context) {
	groups, err := h.store.ListGroups()
	if err != nil {
		internalError(c, err, "list greader tags")
		return
	}

	tags := []gin.H{
		{"id": "user/-/state/com.google/starred"},
		{"id": "user/-/state/com.google/broadcast"},
	}
	for _, group := range groups {
		tags = append(tags, gin.H{
			"id":     "user/-/label/" + group.Name,
			"sortid": fmt.Sprintf("%08X", group.ID),
			"type":   "folder",
		})
	}

	c.JSON(http.StatusOK, gin.H{"tags": tags})
}

func (h *Handler) greaderSubscriptionList(c *gin.Context) {
	infos, err := h.store.ListGreaderFeedInfos()
	if err != nil {
		internalError(c, err, "list greader subscriptions")
		return
	}
	feeds, err := h.store.ListFeeds()
	if err != nil {
		internalError(c, err, "list greader subscriptions")
		return
	}
	linkByID := make(map[int64]string, len(feeds))
	for _, feed := range feeds {
		linkByID[feed.ID] = feed.Link
	}

	subscriptions := make([]gin.H, 0, len(infos))
	for _, info := range infos {
		subscriptions = append(subscriptions, gin.H{
			"id":    "feed/" + strconv.FormatInt(info.FeedID, 10),
			"title": info.Name,
			"categories": []gin.H{{
				"id":    "user/-/label/" + info.GroupName,
				"label": info.GroupName,
			}},
			"sortid":  fmt.Sprintf("%08X", info.FeedID),
			"url":     linkByID[info.FeedID],
			"htmlUrl": info.SiteURL,
		})
	}

	c.JSON(http.StatusOK, gin.H{"subscriptions": subscriptions})
}

type greaderUnreadEntry struct {
	ID                    string `json:"id"`
	Count                 int64  `json:"count"`
	NewestItemTimestampUS string `json:"newestItemTimestampUsec"`
}

func (h *Handler) greaderUnreadCount(c *gin.Context) {
	feeds, err := h.store.ListFeeds()
	if err != nil {
		internalError(c, err, "list greader unread counts")
		return
	}
	newestPerFeed, err := h.store.NewestItemCreatedAtPerFeed()
	if err != nil {
		internalError(c, err, "list greader unread counts")
		return
	}
	infos, err := h.store.ListGreaderFeedInfos()
	if err != nil {
		internalError(c, err, "list greader unread counts")
		return
	}
	groupNameByFeed := make(map[int64]string, len(infos))
	for _, info := range infos {
		groupNameByFeed[info.FeedID] = info.GroupName
	}

	type aggregate struct {
		count  int64
		newest int64
	}
	labelAggregates := make(map[string]*aggregate)
	total := aggregate{}

	entries := make([]greaderUnreadEntry, 0, len(feeds)+1)
	for _, feed := range feeds {
		newest := newestPerFeed[feed.ID]
		total.count += feed.UnreadCount
		if newest > total.newest {
			total.newest = newest
		}
		if feed.UnreadCount > 0 {
			name := groupNameByFeed[feed.ID]
			agg := labelAggregates[name]
			if agg == nil {
				agg = &aggregate{}
				labelAggregates[name] = agg
			}
			agg.count += feed.UnreadCount
			if newest > agg.newest {
				agg.newest = newest
			}
		}
		entries = append(entries, greaderUnreadEntry{
			ID:                    "feed/" + strconv.FormatInt(feed.ID, 10),
			Count:                 feed.UnreadCount,
			NewestItemTimestampUS: strconv.FormatInt(newest*1_000_000, 10),
		})
	}
	for name, agg := range labelAggregates {
		entries = append(entries, greaderUnreadEntry{
			ID:                    "user/-/label/" + name,
			Count:                 agg.count,
			NewestItemTimestampUS: strconv.FormatInt(agg.newest*1_000_000, 10),
		})
	}
	entries = append(entries, greaderUnreadEntry{
		ID:                    "user/-/state/com.google/reading-list",
		Count:                 total.count,
		NewestItemTimestampUS: strconv.FormatInt(total.newest*1_000_000, 10),
	})

	c.JSON(http.StatusOK, gin.H{"max": greaderMaxPageSize, "unreadcounts": entries})
}

// greaderTimeParam parses ot/it (unix seconds) and ts (the mark-all-read
// cutoff), accepting both seconds and the microsecond form clients copy from
// timestampUsec. Zero means unset.
func greaderTimeParam(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid timestamp")
	}
	if parsed >= greaderUsecThreshold {
		parsed /= 1_000_000
	}
	if parsed < 0 {
		return 0, fmt.Errorf("invalid timestamp")
	}
	return parsed, nil
}

// greaderStream is the parsed s= parameter. Unknown=true marks a stream id
// Fusion does not know; those resolve to an empty result, not an error.
type greaderStream struct {
	FeedID  *int64
	Group   *model.Group
	Starred bool
	All     bool // reading-list
	Unknown bool
}

// parseGreaderStream recognizes a stream id and resolves its label to a group.
func (h *Handler) parseGreaderStream(stream string) (greaderStream, error) {
	switch {
	case stream == "" || stream == "user/-/state/com.google/reading-list":
		return greaderStream{All: true}, nil
	case stream == "user/-/state/com.google/starred":
		return greaderStream{Starred: true}, nil
	case strings.HasPrefix(stream, "feed/"):
		id, err := strconv.ParseInt(greaderFeedIDString(stream), 10, 64)
		if err != nil || id <= 0 {
			return greaderStream{}, fmt.Errorf("invalid feed stream")
		}
		return greaderStream{FeedID: &id}, nil
	case strings.HasPrefix(stream, "user/-/label/"):
		name := greaderLabel(stream)
		if name == "" {
			return greaderStream{}, fmt.Errorf("invalid label stream")
		}
		group, err := h.greaderGroupByName(name)
		if err != nil {
			return greaderStream{}, err
		}
		if group == nil {
			return greaderStream{Unknown: true}, nil
		}
		return greaderStream{Group: group}, nil
	default:
		return greaderStream{Unknown: true}, nil
	}
}

// greaderGroupByName resolves a label to a group, or nil when missing.
func (h *Handler) greaderGroupByName(name string) (*model.Group, error) {
	groups, err := h.store.ListGroups()
	if err != nil {
		return nil, err
	}
	for _, group := range groups {
		if group.Name == name {
			return group, nil
		}
	}
	return nil, nil
}

func (h *Handler) greaderStreamItemsIDs(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	stream, err := h.parseGreaderStream(strings.TrimSpace(c.Request.Form.Get("s")))
	if err != nil {
		badRequestError(c, err.Error())
		return
	}
	if stream.Unknown {
		c.JSON(http.StatusOK, gin.H{"itemRefs": []any{}})
		return
	}

	params, ok := h.parseGreaderItemRefsParams(c, stream)
	if !ok {
		return
	}

	refs, err := h.store.ListGreaderItemRefs(params)
	if err != nil {
		internalError(c, err, "list greader item refs")
		return
	}

	itemRefs := make([]gin.H, 0, len(refs))
	for _, ref := range refs {
		itemRefs = append(itemRefs, gin.H{
			"id":            strconv.FormatInt(ref.ID, 10),
			"timestampUsec": strconv.FormatInt(ref.CreatedAt*1_000_000, 10),
		})
	}

	response := gin.H{"itemRefs": itemRefs}
	if len(refs) == params.Limit {
		response["continuation"] = strconv.FormatInt(refs[len(refs)-1].ID, 10)
	}

	c.JSON(http.StatusOK, response)
}

// parseGreaderItemRefsParams reads the stream/items/ids-style filters from the
// request form (xt, ot, it, c, r, n) on top of an already-parsed stream. It
// writes the 400 responses itself and reports false when parsing failed.
func (h *Handler) parseGreaderItemRefsParams(c *gin.Context, stream greaderStream) (store.ListGreaderItemRefsParams, bool) {
	form := c.Request.Form

	params := store.ListGreaderItemRefsParams{
		FeedID:     stream.FeedID,
		GroupID:    groupIDPtr(stream.Group),
		Starred:    stream.Starred,
		UnreadOnly: greaderStateTag(form.Get("xt")) == "read",
	}

	if since, err := greaderTimeParam(form.Get("ot")); err != nil {
		badRequestError(c, err.Error())
		return store.ListGreaderItemRefsParams{}, false
	} else {
		params.SinceCreatedAt = since
	}
	if until, err := greaderTimeParam(form.Get("it")); err != nil {
		badRequestError(c, err.Error())
		return store.ListGreaderItemRefsParams{}, false
	} else {
		params.UntilCreatedAt = until
	}
	if continuation := strings.TrimSpace(form.Get("c")); continuation != "" {
		afterID, parseErr := strconv.ParseInt(continuation, 10, 64)
		if parseErr != nil || afterID <= 0 {
			badRequestError(c, "invalid continuation")
			return store.ListGreaderItemRefsParams{}, false
		}
		params.AfterID = &afterID
	}
	// Only "o" (oldest first) changes the direction; anything else, including
	// an absent r, is newest first, like the original API.
	params.Ascending = strings.TrimSpace(form.Get("r")) == "o"

	params.Limit = greaderDefaultPageSize
	if raw := strings.TrimSpace(form.Get("n")); raw != "" {
		parsed, parseErr := strconv.Atoi(raw)
		if parseErr != nil || parsed <= 0 {
			badRequestError(c, "invalid n")
			return store.ListGreaderItemRefsParams{}, false
		}
		if parsed > greaderMaxPageSize {
			parsed = greaderMaxPageSize
		}
		params.Limit = parsed
	}

	return params, true
}

func groupIDPtr(group *model.Group) *int64 {
	if group == nil {
		return nil
	}
	id := group.ID
	return &id
}

// parseGreaderItemID accepts the id forms clients actually send: plain
// decimal, or the long-form tag:google.com,2005:reader/item/<hex>. The
// long form is exactly 16 lowercase hex digits (zero padded), so a 16-char
// value is parsed as hex — parsing "0000000000000010" as decimal would
// silently point at the wrong item.
func parseGreaderItemID(value string) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("missing item id")
	}

	hexForm := len(value) == 16
	if strings.HasPrefix(value, greaderItemIDPrefix) {
		value = strings.TrimPrefix(value, greaderItemIDPrefix)
		hexForm = true
	}

	if hexForm {
		parsed, err := strconv.ParseInt(value, 16, 64)
		if err != nil || parsed <= 0 {
			return 0, fmt.Errorf("invalid item id")
		}
		return parsed, nil
	}

	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("invalid item id")
	}
	return parsed, nil
}

func (h *Handler) greaderStreamItemsContents(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	rawIDs := c.Request.Form["i"]
	if len(rawIDs) == 0 {
		badRequestError(c, "missing item id")
		return
	}
	ids := make([]int64, 0, len(rawIDs))
	for _, raw := range rawIDs {
		id, err := parseGreaderItemID(raw)
		if err != nil {
			badRequestError(c, err.Error())
			return
		}
		ids = append(ids, id)
	}

	items, err := h.store.ListFeverItems(store.ListFeverItemsParams{WithIDs: ids})
	if err != nil {
		internalError(c, err, "list greader item contents")
		return
	}

	entries, err := h.buildGreaderItemEntries(items)
	if err != nil {
		internalError(c, err, "list greader item contents")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"id":      "user/-/state/com.google/reading-list",
		"updated": time.Now().Unix(),
		"items":   entries,
	})
}

// greaderStreamContentsByPath serves the path-form contents endpoint,
// /reader/api/0/stream/contents/<streamId>: some clients pull whole pages of
// articles this way instead of walking ids and fetching contents separately.
// Filters and pagination follow stream/items/ids.
func (h *Handler) greaderStreamContentsByPath(c *gin.Context, rawStream string) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	streamID := strings.TrimSpace(rawStream)
	stream, err := h.parseGreaderStream(streamID)
	if err != nil {
		badRequestError(c, err.Error())
		return
	}

	response := gin.H{
		"id":      streamID,
		"updated": time.Now().Unix(),
	}
	if stream.Unknown {
		response["items"] = []any{}
		c.JSON(http.StatusOK, response)
		return
	}

	params, ok := h.parseGreaderItemRefsParams(c, stream)
	if !ok {
		return
	}

	refs, err := h.store.ListGreaderItemRefs(params)
	if err != nil {
		internalError(c, err, "list greader stream contents")
		return
	}

	ids := make([]int64, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.ID)
	}
	if len(ids) == 0 {
		response["items"] = []any{}
		c.JSON(http.StatusOK, response)
		return
	}

	items, err := h.store.ListFeverItems(store.ListFeverItemsParams{
		WithIDs: ids,
		SortAsc: params.Ascending,
	})
	if err != nil {
		internalError(c, err, "list greader stream contents")
		return
	}

	entries, err := h.buildGreaderItemEntries(items)
	if err != nil {
		internalError(c, err, "list greader stream contents")
		return
	}

	response["items"] = entries
	if len(refs) == params.Limit {
		response["continuation"] = strconv.FormatInt(refs[len(refs)-1].ID, 10)
	}

	c.JSON(http.StatusOK, response)
}

// buildGreaderItemEntries renders full protocol items: read/starred states
// from the bookmark table, origin and label from the feed infos.
func (h *Handler) buildGreaderItemEntries(items []*model.Item) ([]gin.H, error) {
	savedIDs, err := h.store.ListSavedItemIDs()
	if err != nil {
		return nil, err
	}
	savedSet := make(map[int64]struct{}, len(savedIDs))
	for _, id := range savedIDs {
		savedSet[id] = struct{}{}
	}

	infos, err := h.store.ListGreaderFeedInfos()
	if err != nil {
		return nil, err
	}
	infoByFeed := make(map[int64]store.GreaderFeedInfo, len(infos))
	for _, info := range infos {
		infoByFeed[info.FeedID] = info
	}

	entries := make([]gin.H, 0, len(items))
	for _, item := range items {
		info := infoByFeed[item.FeedID]

		categories := make([]string, 0, 3)
		if !item.Unread {
			categories = append(categories, "user/-/state/com.google/read")
		}
		if _, starred := savedSet[item.ID]; starred {
			categories = append(categories, "user/-/state/com.google/starred")
		}
		if info.GroupName != "" {
			categories = append(categories, "user/-/label/"+info.GroupName)
		}

		published := item.PubDate
		if published == 0 {
			published = item.CreatedAt
		}

		entries = append(entries, gin.H{
			"id":            greaderItemIDPrefix + fmt.Sprintf("%016x", item.ID),
			"crawlTimeMsec": strconv.FormatInt(item.CreatedAt*1000, 10),
			"timestampUsec": strconv.FormatInt(item.CreatedAt*1_000_000, 10),
			"title":         item.Title,
			"published":     published,
			"updated":       published,
			"canonical":     []gin.H{{"href": item.Link}},
			"alternate":     []gin.H{{"href": item.Link, "type": "text/html"}},
			"categories":    categories,
			"origin": gin.H{
				"streamId": "feed/" + strconv.FormatInt(item.FeedID, 10),
				"title":    info.Name,
				"htmlUrl":  info.SiteURL,
			},
			"summary": gin.H{"content": item.Content},
			"author":  "",
		})
	}

	return entries, nil
}

func (h *Handler) greaderEditTag(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}
	form := c.Request.Form

	rawIDs := form["i"]
	if len(rawIDs) == 0 {
		badRequestError(c, "missing item id")
		return
	}
	ids := make([]int64, 0, len(rawIDs))
	for _, raw := range rawIDs {
		id, err := parseGreaderItemID(raw)
		if err != nil {
			badRequestError(c, err.Error())
			return
		}
		ids = append(ids, id)
	}

	switch add := greaderStateTag(form.Get("a")); add {
	case "read":
		if err := h.store.BatchUpdateItemsUnread(ids, false); err != nil {
			internalError(c, err, "greader mark read")
			return
		}
	case "starred":
		for _, id := range ids {
			if err := h.markItemSaved(id); err != nil {
				internalError(c, err, "greader mark saved")
				return
			}
		}
	case "":
	default:
		// Unknown add states (like, broadcast, ...) are ignored.
	}

	switch remove := greaderStateTag(form.Get("r")); remove {
	case "read":
		if err := h.store.BatchUpdateItemsUnread(ids, true); err != nil {
			internalError(c, err, "greader mark unread")
			return
		}
	case "starred":
		for _, id := range ids {
			if err := h.markItemUnsaved(id); err != nil {
				internalError(c, err, "greader mark unsaved")
				return
			}
		}
	case "":
	default:
		// Unknown remove states are ignored.
	}

	c.String(http.StatusOK, "OK")
}

func (h *Handler) greaderMarkAllRead(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	stream, err := h.parseGreaderStream(strings.TrimSpace(c.Request.Form.Get("s")))
	if err != nil {
		badRequestError(c, err.Error())
		return
	}
	// An unknown stream marks nothing, which is a successful no-op.
	if stream.Unknown {
		c.String(http.StatusOK, "OK")
		return
	}

	before, err := greaderTimeParam(c.Request.Form.Get("ts"))
	if err != nil {
		badRequestError(c, err.Error())
		return
	}

	var markErr error
	switch {
	case stream.All:
		if before > 0 {
			markErr = h.store.MarkAllAsReadBeforeCreatedAt(before)
		} else {
			markErr = h.store.MarkAllAsRead(nil)
		}
	case stream.FeedID != nil:
		if _, getErr := h.store.GetFeed(*stream.FeedID); getErr != nil {
			if errors.Is(getErr, store.ErrNotFound) {
				notFoundError(c, "feed")
				return
			}
			internalError(c, getErr, "get feed for greader mark all read")
			return
		}
		if before > 0 {
			markErr = h.store.MarkFeedAsReadBeforeCreatedAt(*stream.FeedID, before)
		} else {
			markErr = h.store.MarkAllAsRead(stream.FeedID)
		}
	case stream.Group != nil:
		if before > 0 {
			markErr = h.store.MarkGroupAsReadBeforeCreatedAt(stream.Group.ID, before)
		} else {
			markErr = h.store.MarkGroupAsRead(stream.Group.ID)
		}
	case stream.Starred:
		// A starred-only mark-all-read has no unread semantics; no-op.
	}
	if markErr != nil {
		internalError(c, markErr, "greader mark all read")
		return
	}

	c.String(http.StatusOK, "OK")
}

// greaderStripFeedPrefix removes leading "feed/" occurrences: the protocol
// passes feed ids as feed/<id>, and clients following the FreshRSS precedent
// also put the feed URL behind the same prefix, sometimes repeatedly.
func greaderStripFeedPrefix(stream string) string {
	for strings.HasPrefix(stream, "feed/") {
		stream = strings.TrimPrefix(stream, "feed/")
	}
	return stream
}

// greaderResolveFeed accepts s= as feed/<id>, feed/<url>, or a raw feed URL
// and resolves it to a feed, so subscribe, unsubscribe and edit work no
// matter which form the client sends. Returns store.ErrNotFound when the
// feed is missing; other failures are caller-internal errors.
func (h *Handler) greaderResolveFeed(stream string) (*model.Feed, error) {
	target := greaderStripFeedPrefix(stream)
	if target == "" {
		return nil, store.ErrNotFound
	}

	if id, err := strconv.ParseInt(target, 10, 64); err == nil && id > 0 {
		return h.store.GetFeed(id)
	}

	feeds, err := h.store.ListFeeds()
	if err != nil {
		return nil, err
	}
	for _, feed := range feeds {
		if feed.Link == target {
			return feed, nil
		}
	}
	return nil, store.ErrNotFound
}

// greaderTargetGroup resolves the a= label to an existing or newly created
// group, falling back to the default group when absent.
func (h *Handler) greaderTargetGroup(label string) (int64, error) {
	if label == "" {
		return 1, nil
	}
	group, err := h.greaderGroupByName(label)
	if err != nil {
		return 0, err
	}
	if group == nil {
		created, err := h.store.CreateGroup(label)
		if err != nil {
			return 0, err
		}
		return created.ID, nil
	}
	return group.ID, nil
}

// greaderCreateFeed inserts a feed for a client subscription and triggers
// the initial pull. The name starts as the link, which the puller replaces
// with the feed's own title. Callers validate the URL first and map errors
// with greaderWriteCreateError.
func (h *Handler) greaderCreateFeed(link, label, name string) (*model.Feed, error) {
	groupID, err := h.greaderTargetGroup(label)
	if err != nil {
		return nil, err
	}

	feedName := strings.TrimSpace(name)
	if feedName == "" {
		feedName = link
	}

	return h.insertFeedAndPull(groupID, feedName, link, "", "", nil)
}

// greaderWriteCreateError maps a feed-creation failure: a UNIQUE violation
// means the feed already exists (400), anything else is a server error.
func greaderWriteCreateError(c *gin.Context, err error) {
	if strings.Contains(err.Error(), "UNIQUE") {
		badRequestError(c, "feed already exists")
		return
	}
	internalError(c, err, "create greader feed")
}

func (h *Handler) greaderQuickAdd(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	// Some clients put the feed URL behind the feed/ prefix; strip it.
	link := greaderStripFeedPrefix(strings.TrimSpace(c.Request.Form.Get("quickadd")))
	if link == "" {
		badRequestError(c, "missing quickadd url")
		return
	}

	// Idempotent: subscribing an existing feed reports it back.
	if existing, err := h.greaderResolveFeed(link); err == nil {
		c.JSON(http.StatusOK, gin.H{
			"query":      link,
			"numResults": 1,
			"streamId":   "feed/" + strconv.FormatInt(existing.ID, 10),
			"streamName": existing.Name,
		})
		return
	}

	if err := httpc.ValidateRequestURL(c.Request.Context(), link, h.config.AllowPrivateFeeds); err != nil {
		badRequestError(c, fmt.Sprintf("invalid URL: %v", err))
		return
	}

	feed, err := h.greaderCreateFeed(link, "", "")
	if err != nil {
		greaderWriteCreateError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"query":      link,
		"numResults": 1,
		"streamId":   "feed/" + strconv.FormatInt(feed.ID, 10),
		"streamName": feed.Name,
	})
}

func (h *Handler) greaderSubscriptionEdit(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}
	form := c.Request.Form

	action := strings.TrimSpace(form.Get("ac"))
	stream := strings.TrimSpace(form.Get("s"))
	label := greaderLabel(strings.TrimSpace(form.Get("a")))
	title := strings.TrimSpace(form.Get("t"))

	if stream == "" {
		badRequestError(c, "missing s")
		return
	}

	switch action {
	case "subscribe":
		h.greaderSubscriptionSubscribe(c, stream, label, title)
	case "unsubscribe":
		h.greaderSubscriptionUnsubscribe(c, stream)
	case "edit":
		h.greaderSubscriptionEditFeed(c, stream, label, title)
	case "":
		badRequestError(c, "missing ac")
	default:
		badRequestError(c, "invalid ac")
	}
}

func (h *Handler) greaderSubscriptionSubscribe(c *gin.Context, stream, label, title string) {
	// Some clients pass the URL (or a second feed/ prefix) behind feed/.
	target := greaderStripFeedPrefix(stream)

	// Subscribe on an existing feed is the client's "add to another folder":
	// Fusion keeps one folder per feed, so it acts as a move.
	if existing, err := h.greaderResolveFeed(target); err == nil {
		groupID, groupErr := h.greaderTargetGroup(label)
		if groupErr != nil {
			internalError(c, groupErr, "resolve greader target group")
			return
		}
		params := store.UpdateFeedParams{GroupID: &groupID}
		if title != "" {
			params.Name = &title
		}
		if updateErr := h.store.UpdateFeed(existing.ID, params); updateErr != nil {
			internalError(c, updateErr, "move greader feed")
			return
		}
		h.puller.Wake()
		c.String(http.StatusOK, "OK")
		return
	}

	if err := httpc.ValidateRequestURL(c.Request.Context(), target, h.config.AllowPrivateFeeds); err != nil {
		badRequestError(c, fmt.Sprintf("invalid URL: %v", err))
		return
	}

	feed, err := h.greaderCreateFeed(target, label, title)
	if err != nil {
		greaderWriteCreateError(c, err)
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"query":    target,
		"streamId": "feed/" + strconv.FormatInt(feed.ID, 10),
	})
}

func (h *Handler) greaderSubscriptionUnsubscribe(c *gin.Context, stream string) {
	existing, err := h.greaderResolveFeed(stream)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "feed")
			return
		}
		internalError(c, err, "resolve greader feed")
		return
	}

	if err := h.store.DeleteFeed(existing.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "feed")
			return
		}
		internalError(c, err, "delete greader feed")
		return
	}
	h.puller.Wake()

	c.String(http.StatusOK, "OK")
}

func (h *Handler) greaderSubscriptionEditFeed(c *gin.Context, stream, label, title string) {
	existing, err := h.greaderResolveFeed(stream)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "feed")
			return
		}
		internalError(c, err, "resolve greader feed")
		return
	}

	params := store.UpdateFeedParams{}
	if title != "" {
		params.Name = &title
	}
	if label != "" {
		groupID, groupErr := h.greaderTargetGroup(label)
		if groupErr != nil {
			internalError(c, groupErr, "resolve greader target group")
			return
		}
		params.GroupID = &groupID
	}

	if err := h.store.UpdateFeed(existing.ID, params); err != nil {
		internalError(c, err, "edit greader feed")
		return
	}
	h.puller.Wake()

	c.String(http.StatusOK, "OK")
}

func (h *Handler) greaderRenameTag(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}
	form := c.Request.Form

	oldName := greaderLabel(strings.TrimSpace(form.Get("s")))
	newName := greaderLabel(strings.TrimSpace(form.Get("a")))
	if oldName == "" || newName == "" {
		badRequestError(c, "invalid label")
		return
	}

	group, err := h.greaderGroupByName(oldName)
	if err != nil {
		internalError(c, err, "get group for greader rename")
		return
	}
	if group == nil {
		notFoundError(c, "group")
		return
	}

	if err := h.store.UpdateGroup(group.ID, newName); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "group")
			return
		}
		internalError(c, err, "rename greader group")
		return
	}

	c.String(http.StatusOK, "OK")
}

func (h *Handler) greaderDisableTag(c *gin.Context) {
	if err := c.Request.ParseForm(); err != nil {
		badRequestError(c, "invalid request")
		return
	}

	name := greaderLabel(strings.TrimSpace(c.Request.Form.Get("s")))
	if name == "" {
		badRequestError(c, "invalid label")
		return
	}

	group, err := h.greaderGroupByName(name)
	if err != nil {
		internalError(c, err, "get group for greader disable")
		return
	}
	if group == nil {
		notFoundError(c, "group")
		return
	}

	if err := h.store.DeleteGroup(group.ID); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			badRequestError(c, err.Error())
			return
		}
		if errors.Is(err, store.ErrNotFound) {
			notFoundError(c, "group")
			return
		}
		internalError(c, err, "delete greader group")
		return
	}

	c.String(http.StatusOK, "OK")
}
