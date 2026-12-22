package handler

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
)

func decodeErrorBody(t *testing.T, body []byte) string {
	t.Helper()
	var payload struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode error response: %v (body: %s)", err, body)
	}
	return payload.Error
}

func TestGroupNameConflictReturnsBadRequest(t *testing.T) {
	h, st := newAnonTestHandler(t, &recordingPuller{})
	router := h.SetupRouter()

	existing, err := st.CreateGroup("Tech")
	if err != nil {
		t.Fatalf("create existing group: %v", err)
	}
	other, err := st.CreateGroup("News")
	if err != nil {
		t.Fatalf("create other group: %v", err)
	}

	w := performRequest(router, http.MethodPost, "/api/groups", mustJSONBody(t, map[string]any{
		"name": existing.Name,
	}), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("create duplicate group: expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if got := decodeErrorBody(t, w.Body.Bytes()); got != "group name already exists" {
		t.Errorf("create duplicate group error = %q", got)
	}

	w = performRequest(router, http.MethodPatch, "/api/groups/"+strconv.FormatInt(other.ID, 10), mustJSONBody(t, map[string]any{
		"name": existing.Name,
	}), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("update duplicate group: expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if got := decodeErrorBody(t, w.Body.Bytes()); got != "group name already exists" {
		t.Errorf("update duplicate group error = %q", got)
	}
}

func TestFeedLinkConflictReturnsBadRequest(t *testing.T) {
	h, st := newAnonTestHandler(t, &recordingPuller{})
	router := h.SetupRouter()

	existing, err := st.CreateFeed(1, "Feed One", "http://192.0.2.10/existing.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create existing feed: %v", err)
	}
	other, err := st.CreateFeed(1, "Feed Two", "http://192.0.2.11/other.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create other feed: %v", err)
	}

	w := performRequest(router, http.MethodPost, "/api/feeds", mustJSONBody(t, map[string]any{
		"group_id": 1,
		"name":     "Duplicate",
		"link":     existing.Link,
	}), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("create duplicate feed: expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if got := decodeErrorBody(t, w.Body.Bytes()); got != "feed link already exists" {
		t.Errorf("create duplicate feed error = %q", got)
	}

	w = performRequest(router, http.MethodPatch, "/api/feeds/"+strconv.FormatInt(other.ID, 10), mustJSONBody(t, map[string]any{
		"link": existing.Link,
	}), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusBadRequest {
		t.Fatalf("update duplicate feed: expected 400, got %d: %s", w.Code, w.Body.String())
	}
	if got := decodeErrorBody(t, w.Body.Bytes()); got != "feed link already exists" {
		t.Errorf("update duplicate feed error = %q", got)
	}
}
