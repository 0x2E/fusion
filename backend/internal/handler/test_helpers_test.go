package handler

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/0x2E/fusion/internal/config"
	"github.com/0x2E/fusion/internal/model"
	"github.com/0x2E/fusion/internal/store"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

const testPassword = "secret"

// templateDBDir holds the migrated template database; TestMain removes it.
var templateDBDir string

// migratedTemplateDB returns the path of a fully migrated, closed database.
// Running every migration costs ~160ms per store.New under -race and used to
// dominate this package's runtime, so tests start from a copy of this file.
var migratedTemplateDB = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "fusion-handler-test-")
	if err != nil {
		return "", err
	}
	templateDBDir = dir

	path := filepath.Join(dir, "template.db")
	st, err := store.New(path)
	if err != nil {
		return "", err
	}
	// Closing the last connection checkpoints the WAL, leaving one
	// self-contained file to copy.
	if err := st.Close(); err != nil {
		return "", err
	}
	return path, nil
})

func TestMain(m *testing.M) {
	code := m.Run()
	if templateDBDir != "" {
		_ = os.RemoveAll(templateDBDir)
	}
	os.Exit(code)
}

// newMigratedStore opens a store on a private copy of the migrated template.
// It returns the database path too, for tests that need a second connection.
func newMigratedStore(t *testing.T) (*store.Store, string) {
	t.Helper()

	template, err := migratedTemplateDB()
	if err != nil {
		t.Fatalf("create migrated template database: %v", err)
	}
	data, err := os.ReadFile(template)
	if err != nil {
		t.Fatalf("read template database: %v", err)
	}
	dbPath := filepath.Join(t.TempDir(), "test.db")
	if err := os.WriteFile(dbPath, data, 0o600); err != nil {
		t.Fatalf("copy template database: %v", err)
	}

	st, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("create store: %v", err)
	}
	return st, dbPath
}

// testPasswordHash is a shared bcrypt.MinCost hash of testPassword. Login tests
// only need a hash that verifies; the production cost (bcrypt.DefaultCost)
// costs ~0.7s per call under -race.
var testPasswordHash = sync.OnceValue(func() string {
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		panic(fmt.Sprintf("hash test password: %v", err))
	}
	return string(hash)
})

// newTestHandler creates a Handler on a fresh temp store, filling the config
// defaults shared by handler tests.
//
// New hashes any configured password with bcrypt.DefaultCost, which dominated
// the package's -race runtime. When cfg.Password is set, this helper therefore
// builds the handler without a password and installs the same derived state
// New would (see TestNewTestHandlerMatchesNew), backed by testPasswordHash. The
// password must be testPassword for session login to succeed. Tests that
// exercise New's own auth wiring must call New directly.
func newTestHandler(t *testing.T, cfg *config.Config, puller Puller) (*Handler, *store.Store) {
	t.Helper()

	st, dbPath := newMigratedStore(t)
	testDBPaths.Store(st, dbPath)
	t.Cleanup(func() {
		testDBPaths.Delete(st)
		if err := st.Close(); err != nil {
			t.Errorf("close store: %v", err)
		}
	})

	c := *cfg
	if c.FeverUsername == "" {
		c.FeverUsername = "fusion"
	}
	if c.PullTimeout == 0 {
		c.PullTimeout = 30
	}
	if c.LoginRateLimit == 0 {
		c.LoginRateLimit = 10
	}
	if c.LoginWindow == 0 {
		c.LoginWindow = 60
	}
	if c.LoginBlock == 0 {
		c.LoginBlock = 300
	}

	password := c.Password
	c.Password = ""
	h, err := New(st, &c, puller)
	if err != nil {
		t.Fatalf("new handler: %v", err)
	}
	c.Password = password

	if strings.TrimSpace(password) != "" {
		h.passwordEnabled = true
		h.allowAnonAPI = false
		h.passwordHash = testPasswordHash()
		h.feverAPIKey = deriveFeverAPIKey(c.FeverUsername, password)
		h.greaderToken = deriveGReaderToken(password)
	}

	return h, st
}

// testDBPaths maps stores created by newTestHandler to their database file, so
// setItemCreatedAt can reach the table without a production seam.
var testDBPaths sync.Map

// setItemCreatedAt overwrites items.created_at through a second connection.
// created_at defaults to unixepoch() (one-second granularity), and the store
// offers no way to set it, so tests that need items crawled at distinct times
// write it directly instead of sleeping.
func setItemCreatedAt(t *testing.T, st *store.Store, itemID, createdAt int64) {
	t.Helper()

	dbPath, ok := testDBPaths.Load(st)
	if !ok {
		t.Fatal("store was not created by newTestHandler")
	}
	db, err := sql.Open("sqlite", dbPath.(string))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(
		`UPDATE items SET created_at = :created_at WHERE id = :id`,
		sql.Named("created_at", createdAt), sql.Named("id", itemID),
	); err != nil {
		t.Fatalf("set item created_at: %v", err)
	}
}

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

func multipartFormBody(t *testing.T, values url.Values) (*bytes.Buffer, string) {
	t.Helper()

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for key, vals := range values {
		for _, val := range vals {
			if err := w.WriteField(key, val); err != nil {
				t.Fatalf("write multipart field %q: %v", key, err)
			}
		}
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close multipart body: %v", err)
	}
	return &buf, w.FormDataContentType()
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
