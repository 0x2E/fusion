package handler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
	"github.com/gin-gonic/gin"
)

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	return gin.New()
}

func mustJSONBody(t *testing.T, payload any) *bytes.Reader {
	t.Helper()

	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}

	return bytes.NewReader(body)
}

func performRequest(
	r http.Handler,
	method, target string,
	body io.Reader,
	headers map[string]string,
	cookies ...*http.Cookie,
) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func createTestItem(t *testing.T, st *store.Store, feedID int64, guid, title, link, content string, pubDate int64) (*model.Item, error) {
	t.Helper()

	created, err := st.BatchCreateItemsIgnore(feedID, []store.BatchCreateItemInput{{
		GUID:    guid,
		Title:   title,
		Link:    link,
		Content: content,
		PubDate: pubDate,
	}})
	if err != nil {
		return nil, err
	}
	if created == 0 {
		return nil, fmt.Errorf("item with guid %q already exists", guid)
	}

	feedIDCopy := feedID
	items, err := st.ListItems(store.ListItemsParams{FeedID: &feedIDCopy})
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if item.GUID == guid {
			return item, nil
		}
	}
	return nil, fmt.Errorf("created item with guid %q not found", guid)
}
