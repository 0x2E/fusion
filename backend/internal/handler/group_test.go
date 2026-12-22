package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
)

func newGroupTestRouter(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()

	// No password: the group routes are reachable without a session.
	h, st := newTestHandler(t, &config.Config{}, noopPuller{})
	return h.SetupRouter(), st
}

func groupPath(id int64) string {
	return "/api/groups/" + strconv.FormatInt(id, 10)
}

func jsonHeaders() map[string]string {
	return map[string]string{"Content-Type": "application/json"}
}

func decodeGroup(t *testing.T, w *httptest.ResponseRecorder) model.Group {
	t.Helper()

	var payload struct {
		Data model.Group `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal group: %v (body: %s)", err, w.Body.String())
	}
	return payload.Data
}

func createGroupViaAPI(t *testing.T, router http.Handler, name string) model.Group {
	t.Helper()

	w := performRequest(router, http.MethodPost, "/api/groups", mustJSONBody(t, map[string]string{"name": name}), jsonHeaders())
	if w.Code != http.StatusOK {
		t.Fatalf("POST /api/groups = %d, want 200: %s", w.Code, w.Body.String())
	}
	return decodeGroup(t, w)
}

func TestListGroups(t *testing.T) {
	router, _ := newGroupTestRouter(t)
	createGroupViaAPI(t, router, "Tech")

	w := performRequest(router, http.MethodGet, "/api/groups", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/groups = %d, want 200: %s", w.Code, w.Body.String())
	}

	var payload struct {
		Data  []model.Group `json:"data"`
		Total int           `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if payload.Total != 2 || len(payload.Data) != 2 {
		t.Fatalf("total = %d, len = %d, want the default group plus Tech", payload.Total, len(payload.Data))
	}
	if payload.Data[0].ID != store.DefaultGroupID || payload.Data[1].Name != "Tech" {
		t.Fatalf("groups = %+v, want the default group first, then Tech", payload.Data)
	}
}

func TestGetGroup(t *testing.T) {
	router, _ := newGroupTestRouter(t)
	created := createGroupViaAPI(t, router, "Tech")

	tests := []struct {
		name       string
		path       string
		wantStatus int
		wantName   string
	}{
		{name: "existing", path: groupPath(created.ID), wantStatus: http.StatusOK, wantName: "Tech"},
		{name: "default group", path: groupPath(store.DefaultGroupID), wantStatus: http.StatusOK, wantName: "Default"},
		{name: "unknown id", path: groupPath(9999), wantStatus: http.StatusNotFound},
		{name: "non-numeric id", path: "/api/groups/abc", wantStatus: http.StatusBadRequest},
		{name: "fractional id", path: "/api/groups/1.5", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := performRequest(router, http.MethodGet, tt.path, nil, nil)
			if w.Code != tt.wantStatus {
				t.Fatalf("GET %s = %d, want %d: %s", tt.path, w.Code, tt.wantStatus, w.Body.String())
			}
			if tt.wantStatus == http.StatusOK {
				if got := decodeGroup(t, w); got.Name != tt.wantName {
					t.Fatalf("name = %q, want %q", got.Name, tt.wantName)
				}
			}
		})
	}
}

func TestCreateGroup(t *testing.T) {
	tests := []struct {
		name       string
		body       string
		wantStatus int
	}{
		{name: "valid", body: `{"name":"News"}`, wantStatus: http.StatusOK},
		{name: "missing name", body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "empty name", body: `{"name":""}`, wantStatus: http.StatusBadRequest},
		{name: "whitespace only", body: `{"name":"   "}`, wantStatus: http.StatusBadRequest},
		{name: "wrong type", body: `{"name":123}`, wantStatus: http.StatusBadRequest},
		{name: "malformed json", body: `{"name":`, wantStatus: http.StatusBadRequest},
		{name: "duplicate of the default group", body: `{"name":"Default"}`, wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router, _ := newGroupTestRouter(t)

			w := performRequest(router, http.MethodPost, "/api/groups", strings.NewReader(tt.body), jsonHeaders())
			if w.Code != tt.wantStatus {
				t.Fatalf("POST /api/groups %s = %d, want %d: %s", tt.body, w.Code, tt.wantStatus, w.Body.String())
			}
			if tt.wantStatus != http.StatusOK {
				return
			}

			created := decodeGroup(t, w)
			if created.ID == 0 || created.Name != "News" {
				t.Fatalf("created group = %+v, want an ID and name News", created)
			}
			if got := performRequest(router, http.MethodGet, groupPath(created.ID), nil, nil); got.Code != http.StatusOK {
				t.Fatalf("created group is not readable: %d", got.Code)
			}
		})
	}
}

func TestCreateGroupRejectsDuplicateName(t *testing.T) {
	router, _ := newGroupTestRouter(t)
	createGroupViaAPI(t, router, "Tech")

	w := performRequest(router, http.MethodPost, "/api/groups", mustJSONBody(t, map[string]string{"name": "Tech"}), jsonHeaders())
	if w.Code != http.StatusBadRequest {
		t.Fatalf("duplicate POST = %d, want 400: %s", w.Code, w.Body.String())
	}
}

func TestUpdateGroup(t *testing.T) {
	router, _ := newGroupTestRouter(t)
	created := createGroupViaAPI(t, router, "Tech")
	createGroupViaAPI(t, router, "News")

	tests := []struct {
		name       string
		path       string
		body       string
		wantStatus int
		wantName   string
	}{
		{name: "rename", path: groupPath(created.ID), body: `{"name":"Technology"}`, wantStatus: http.StatusOK, wantName: "Technology"},
		{name: "rename the default group", path: groupPath(store.DefaultGroupID), body: `{"name":"Inbox"}`, wantStatus: http.StatusOK, wantName: "Inbox"},
		{name: "unknown id", path: groupPath(9999), body: `{"name":"X"}`, wantStatus: http.StatusNotFound},
		{name: "non-numeric id", path: "/api/groups/abc", body: `{"name":"X"}`, wantStatus: http.StatusBadRequest},
		{name: "missing name", path: groupPath(created.ID), body: `{}`, wantStatus: http.StatusBadRequest},
		{name: "empty name", path: groupPath(created.ID), body: `{"name":""}`, wantStatus: http.StatusBadRequest},
		{name: "name taken by another group", path: groupPath(created.ID), body: `{"name":"News"}`, wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := performRequest(router, http.MethodPatch, tt.path, strings.NewReader(tt.body), jsonHeaders())
			if w.Code != tt.wantStatus {
				t.Fatalf("PATCH %s %s = %d, want %d: %s", tt.path, tt.body, w.Code, tt.wantStatus, w.Body.String())
			}
			if tt.wantStatus == http.StatusOK {
				if got := decodeGroup(t, w); got.Name != tt.wantName {
					t.Fatalf("name = %q, want %q", got.Name, tt.wantName)
				}
			}
		})
	}

	// A rejected rename must leave the stored name untouched.
	w := performRequest(router, http.MethodGet, groupPath(created.ID), nil, nil)
	if got := decodeGroup(t, w); got.Name != "Technology" {
		t.Fatalf("name after rejected renames = %q, want Technology", got.Name)
	}
}

func TestDeleteGroupMovesFeedsToDefaultGroup(t *testing.T) {
	router, st := newGroupTestRouter(t)
	group := createGroupViaAPI(t, router, "Tech")

	feed, err := st.CreateFeed(group.ID, "Feed", "https://example.com/feed.xml", "", "", nil, false)
	if err != nil {
		t.Fatalf("create feed: %v", err)
	}

	w := performRequest(router, http.MethodDelete, groupPath(group.ID), nil, nil)
	if w.Code != http.StatusNoContent {
		t.Fatalf("DELETE %s = %d, want 204: %s", groupPath(group.ID), w.Code, w.Body.String())
	}
	if w.Body.Len() != 0 {
		t.Fatalf("expected an empty 204 body, got %q", w.Body.String())
	}

	if got := performRequest(router, http.MethodGet, groupPath(group.ID), nil, nil); got.Code != http.StatusNotFound {
		t.Fatalf("GET deleted group = %d, want 404", got.Code)
	}

	moved, err := st.GetFeed(feed.ID)
	if err != nil {
		t.Fatalf("the feed must survive its group's deletion: %v", err)
	}
	if moved.GroupID != store.DefaultGroupID {
		t.Fatalf("feed group = %d, want the default group %d", moved.GroupID, store.DefaultGroupID)
	}
}

func TestDeleteGroupErrors(t *testing.T) {
	router, _ := newGroupTestRouter(t)

	tests := []struct {
		name       string
		path       string
		wantStatus int
	}{
		{name: "default group is protected", path: groupPath(store.DefaultGroupID), wantStatus: http.StatusBadRequest},
		{name: "unknown id", path: groupPath(9999), wantStatus: http.StatusNotFound},
		{name: "non-numeric id", path: "/api/groups/abc", wantStatus: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := performRequest(router, http.MethodDelete, tt.path, nil, nil)
			if w.Code != tt.wantStatus {
				t.Fatalf("DELETE %s = %d, want %d: %s", tt.path, w.Code, tt.wantStatus, w.Body.String())
			}
		})
	}

	if w := performRequest(router, http.MethodGet, groupPath(store.DefaultGroupID), nil, nil); w.Code != http.StatusOK {
		t.Fatalf("the default group must still exist after the rejected delete, got %d", w.Code)
	}
}

func TestGroupRoutesRequireSession(t *testing.T) {
	h, _ := newTestHandler(t, &config.Config{Password: testPassword}, noopPuller{})
	router := h.SetupRouter()

	requests := []struct{ method, path string }{
		{http.MethodGet, "/api/groups"},
		{http.MethodGet, groupPath(1)},
		{http.MethodPost, "/api/groups"},
		{http.MethodPatch, groupPath(1)},
		{http.MethodDelete, groupPath(2)},
	}
	for _, r := range requests {
		w := performRequest(router, r.method, r.path, strings.NewReader(`{"name":"x"}`), jsonHeaders())
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s without a session = %d, want 401", r.method, r.path, w.Code)
		}
	}
}
