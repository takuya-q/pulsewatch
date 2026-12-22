package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/takuya-q/pulsewatch/internal/domain"
	"github.com/takuya-q/pulsewatch/web"
)

type fakeStore struct {
	mu          sync.Mutex
	pingErr     error
	nextUserID  int64
	nextMonID   int64
	usersByID   map[int64]domain.User
	usersByMail map[string]int64
	usersBySlug map[string]int64
	monitors    map[int64]domain.Monitor
	checks      map[int64][]domain.CheckResult
	incidents   map[int64][]domain.Incident
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		nextUserID:  1,
		nextMonID:   1,
		usersByID:   make(map[int64]domain.User),
		usersByMail: make(map[string]int64),
		usersBySlug: make(map[string]int64),
		monitors:    make(map[int64]domain.Monitor),
		checks:      make(map[int64][]domain.CheckResult),
		incidents:   make(map[int64][]domain.Incident),
	}
}

func (f *fakeStore) Ping(_ context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.pingErr
}

func (f *fakeStore) CreateUser(_ context.Context, email, passwordHash, statusSlug string) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, exists := f.usersByMail[email]; exists {
		return domain.User{}, domain.ErrConflict
	}
	if _, exists := f.usersBySlug[statusSlug]; exists {
		return domain.User{}, domain.ErrConflict
	}
	u := domain.User{
		ID:           f.nextUserID,
		Email:        email,
		PasswordHash: passwordHash,
		StatusSlug:   statusSlug,
		CreatedAt:    time.Now().UTC(),
	}
	f.nextUserID++
	f.usersByID[u.ID] = u
	f.usersByMail[email] = u.ID
	f.usersBySlug[statusSlug] = u.ID
	return u, nil
}

func (f *fakeStore) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, ok := f.usersByMail[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return f.usersByID[id], nil
}

func (f *fakeStore) GetUserByID(_ context.Context, id int64) (domain.User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.usersByID[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (f *fakeStore) CreateMonitor(_ context.Context, userID int64, in domain.CreateMonitorInput) (domain.Monitor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	isActive := true
	if in.IsActive != nil {
		isActive = *in.IsActive
	}
	isPublic := true
	if in.IsPublic != nil {
		isPublic = *in.IsPublic
	}
	m := domain.Monitor{
		ID:               f.nextMonID,
		UserID:           userID,
		Name:             in.Name,
		URL:              in.URL,
		IntervalSec:      in.IntervalSec,
		TimeoutMS:        in.TimeoutMS,
		ExpectedStatus:   in.ExpectedStatus,
		FailureThreshold: in.FailureThreshold,
		WebhookURL:       in.WebhookURL,
		IsActive:         isActive,
		IsPublic:         isPublic,
		Status:           domain.StatusUnknown,
		NextCheckAt:      now,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	f.nextMonID++
	f.monitors[m.ID] = m
	return m, nil
}

func (f *fakeStore) ListMonitorsByUser(_ context.Context, userID int64) ([]domain.MonitorSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]domain.MonitorSummary, 0)
	for _, m := range f.monitors {
		if m.UserID == userID {
			out = append(out, domain.MonitorSummary{Monitor: m, Uptime24h: 100})
		}
	}
	return out, nil
}

func (f *fakeStore) GetMonitorByID(_ context.Context, userID, monitorID int64) (domain.MonitorSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.monitors[monitorID]
	if !ok || m.UserID != userID {
		return domain.MonitorSummary{}, domain.ErrNotFound
	}
	return domain.MonitorSummary{Monitor: m, Uptime24h: 100}, nil
}

func (f *fakeStore) UpdateMonitor(_ context.Context, userID, monitorID int64, in domain.UpdateMonitorInput) (domain.Monitor, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.monitors[monitorID]
	if !ok || m.UserID != userID {
		return domain.Monitor{}, domain.ErrNotFound
	}
	if in.Name != nil {
		m.Name = strings.TrimSpace(*in.Name)
	}
	if in.URL != nil {
		m.URL = strings.TrimSpace(*in.URL)
	}
	if in.IntervalSec != nil {
		m.IntervalSec = *in.IntervalSec
	}
	if in.TimeoutMS != nil {
		m.TimeoutMS = *in.TimeoutMS
	}
	if in.ExpectedStatus != nil {
		m.ExpectedStatus = *in.ExpectedStatus
	}
	if in.FailureThreshold != nil {
		m.FailureThreshold = *in.FailureThreshold
	}
	if in.WebhookURL != nil {
		trimmed := strings.TrimSpace(*in.WebhookURL)
		if trimmed == "" {
			m.WebhookURL = nil
		} else {
			m.WebhookURL = &trimmed
		}
	}
	if in.IsActive != nil {
		m.IsActive = *in.IsActive
	}
	if in.IsPublic != nil {
		m.IsPublic = *in.IsPublic
	}
	m.UpdatedAt = time.Now().UTC()
	f.monitors[monitorID] = m
	return m, nil
}

func (f *fakeStore) DeleteMonitor(_ context.Context, userID, monitorID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.monitors[monitorID]
	if !ok || m.UserID != userID {
		return domain.ErrNotFound
	}
	delete(f.monitors, monitorID)
	return nil
}

func (f *fakeStore) ListChecks(_ context.Context, userID, monitorID int64, limit int) ([]domain.CheckResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.monitors[monitorID]
	if !ok || m.UserID != userID {
		return nil, domain.ErrNotFound
	}
	list := f.checks[monitorID]
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (f *fakeStore) ListIncidents(_ context.Context, userID, monitorID int64, limit int) ([]domain.Incident, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.monitors[monitorID]
	if !ok || m.UserID != userID {
		return nil, domain.ErrNotFound
	}
	list := f.incidents[monitorID]
	if len(list) > limit {
		list = list[:limit]
	}
	return list, nil
}

func (f *fakeStore) GetPublicStatus(_ context.Context, slug string) (domain.PublicStatusPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	userID, ok := f.usersBySlug[slug]
	if !ok {
		return domain.PublicStatusPage{}, domain.ErrNotFound
	}
	monitors := make([]domain.PublicMonitorStatus, 0)
	for _, m := range f.monitors {
		if m.UserID == userID && m.IsPublic && m.IsActive {
			monitors = append(monitors, domain.PublicMonitorStatus{
				ID:           m.ID,
				Name:         m.Name,
				URL:          m.URL,
				Status:       m.Status,
				Uptime24h:    100,
				RecentChecks: []domain.PublicCheckBar{},
			})
		}
	}
	return domain.PublicStatusPage{
		Slug:          slug,
		OverallStatus: "operational",
		UpdatedAt:     time.Now().UTC(),
		Monitors:      monitors,
		Incidents:     []domain.Incident{},
	}, nil
}

func newTestServer(store *fakeStore, allowPrivateIPs bool) *Server {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewServer(store, "super-secret-test-key-123456", allowPrivateIPs, logger)
}

func doJSONRequest(handler http.Handler, method, target, token string, body any) *httptest.ResponseRecorder {
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, target, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func registerUser(t *testing.T, handler http.Handler, email, password, slug string) authResponse {
	t.Helper()
	rec := doJSONRequest(handler, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email":       email,
		"password":    password,
		"status_slug": slug,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on register, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp authResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode auth response: %v", err)
	}
	return resp
}

func TestHealthz_And_OpenAPI(t *testing.T) {
	store := newFakeStore()
	handler := newTestServer(store, false).Handler()

	rec := doJSONRequest(handler, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /healthz, got %d", rec.Code)
	}

	store.pingErr = errors.New("db down")
	rec = doJSONRequest(handler, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 on degraded /healthz, got %d", rec.Code)
	}

	rec = doJSONRequest(handler, http.MethodGet, "/openapi.yaml", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /openapi.yaml, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "openapi: 3.0.3") {
		t.Fatalf("expected openapi YAML content, got %q", rec.Body.String()[:min(40, rec.Body.Len())])
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/yaml") {
		t.Fatalf("expected application/yaml content type, got %q", ct)
	}
}

func TestAuth_RegisterLoginMe(t *testing.T) {
	store := newFakeStore()
	handler := newTestServer(store, false).Handler()

	// Weak password rejected.
	rec := doJSONRequest(handler, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email":    "alice@example.com",
		"password": "short",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for short password, got %d", rec.Code)
	}

	// Register succeeds and auto-generates status_slug.
	reg := registerUser(t, handler, "Alice@Example.com", "strong-password-1", "")
	if reg.Token == "" {
		t.Fatal("expected non-empty JWT token")
	}
	if reg.User.Email != "alice@example.com" {
		t.Fatalf("expected normalized email alice@example.com, got %q", reg.User.Email)
	}
	if err := domain.ValidateSlug(reg.User.StatusSlug); err != nil {
		t.Fatalf("expected valid generated status slug %q: %v", reg.User.StatusSlug, err)
	}

	// Duplicate email returns 409.
	rec = doJSONRequest(handler, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email":    "alice@example.com",
		"password": "strong-password-1",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for duplicate email, got %d", rec.Code)
	}

	// Wrong password returns 401.
	rec = doJSONRequest(handler, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "alice@example.com",
		"password": "wrong-password",
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong password, got %d", rec.Code)
	}

	// Login succeeds.
	rec = doJSONRequest(handler, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email":    "alice@example.com",
		"password": "strong-password-1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on login, got %d: %s", rec.Code, rec.Body.String())
	}

	// /me rejects missing token and accepts valid token.
	rec = doJSONRequest(handler, http.MethodGet, "/api/v1/auth/me", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on /me without token, got %d", rec.Code)
	}
	rec = doJSONRequest(handler, http.MethodGet, "/api/v1/auth/me", reg.Token, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /me with token, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "password_hash") {
		t.Fatal("response must never expose password_hash")
	}
}

func TestMonitors_CRUD_OwnershipAndSSRF(t *testing.T) {
	store := newFakeStore()
	handler := newTestServer(store, false).Handler()

	alice := registerUser(t, handler, "alice@example.com", "strong-password-1", "alice-status")
	bob := registerUser(t, handler, "bob@example.com", "strong-password-2", "bob-status")

	// SSRF rejected on POST monitor URL.
	rec := doJSONRequest(handler, http.MethodPost, "/api/v1/monitors", alice.Token, map[string]any{
		"name": "Local Probe",
		"url":  "http://127.0.0.1:8080/health",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for loopback monitor URL, got %d: %s", rec.Code, rec.Body.String())
	}

	// SSRF rejected on POST webhook_url.
	rec = doJSONRequest(handler, http.MethodPost, "/api/v1/monitors", alice.Token, map[string]any{
		"name":        "Public API",
		"url":         "https://api.example.com/health",
		"webhook_url": "http://169.254.169.254/latest/meta-data",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for metadata webhook_url, got %d: %s", rec.Code, rec.Body.String())
	}

	// Valid monitor creation.
	rec = doJSONRequest(handler, http.MethodPost, "/api/v1/monitors", alice.Token, map[string]any{
		"name":        "Public API",
		"url":         "https://api.example.com/health",
		"webhook_url": "https://hooks.example.com/pulsewatch",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create monitor, got %d: %s", rec.Code, rec.Body.String())
	}
	var created domain.Monitor
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created monitor: %v", err)
	}
	monPath := "/api/v1/monitors/" + strconv.FormatInt(created.ID, 10)

	// SSRF rejected on PATCH webhook_url.
	rec = doJSONRequest(handler, http.MethodPatch, monPath, alice.Token, map[string]any{
		"webhook_url": "http://localhost:9000/hook",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for localhost webhook_url on PATCH, got %d: %s", rec.Code, rec.Body.String())
	}

	// Bob cannot read, update, or delete Alice's monitor.
	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodGet, monPath, nil},
		{http.MethodPatch, monPath, map[string]any{"name": "Hijacked"}},
		{http.MethodDelete, monPath, nil},
		{http.MethodGet, monPath + "/checks", nil},
		{http.MethodGet, monPath + "/incidents", nil},
	} {
		rec = doJSONRequest(handler, tc.method, tc.path, bob.Token, tc.body)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for bob %s %s, got %d", tc.method, tc.path, rec.Code)
		}
	}

	// Alice updates and deletes her monitor.
	rec = doJSONRequest(handler, http.MethodPatch, monPath, alice.Token, map[string]any{
		"name":         "Public API v2",
		"interval_sec": 30,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on PATCH monitor, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doJSONRequest(handler, http.MethodDelete, monPath, alice.Token, nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204 on DELETE monitor, got %d", rec.Code)
	}
}

func TestPublicStatus_NoAuthAndNoWebhookLeak(t *testing.T) {
	store := newFakeStore()
	handler := newTestServer(store, false).Handler()

	alice := registerUser(t, handler, "alice@example.com", "strong-password-1", "team-alpha")
	secretHook := "https://hooks.example.com/super-secret-token-xyz"

	rec := doJSONRequest(handler, http.MethodPost, "/api/v1/monitors", alice.Token, map[string]any{
		"name":        "Docs",
		"url":         "https://docs.example.com",
		"webhook_url": secretHook,
		"is_public":   true,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201 on create monitor, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doJSONRequest(handler, http.MethodGet, "/api/v1/public/status/team-alpha", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on public status page, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "webhook_url") || strings.Contains(body, secretHook) {
		t.Fatalf("public status page leaked webhook_url: %s", body)
	}
	if !strings.Contains(body, "Docs") {
		t.Fatalf("expected public monitor Docs in response, got %s", body)
	}

	rec = doJSONRequest(handler, http.MethodGet, "/api/v1/public/status/bad!slug", "", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid slug, got %d", rec.Code)
	}
}

func TestUIHandler_RoutesAndNoAPIOverlap(t *testing.T) {
	store := newFakeStore()
	srv := newTestServer(store, false)
	srv.SetUIHandler(web.Handler())
	handler := srv.Handler()

	// UI routes return expected HTML/CSS/JS assets.
	for _, tc := range []struct {
		path     string
		wantType string
		wantBody string
	}{
		{"/", "text/html", "PulseWatch Dashboard"},
		{"/status/demo", "text/html", "PulseWatch Status"},
		{"/style.css", "text/css", "--accent"},
		{"/app.js", "application/javascript", "pulsewatch_token"},
		{"/status.js", "application/javascript", "/api/v1/public/status/"},
	} {
		rec := doJSONRequest(handler, http.MethodGet, tc.path, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 on %s, got %d", tc.path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, tc.wantType) {
			t.Fatalf("expected Content-Type containing %q on %s, got %q", tc.wantType, tc.path, ct)
		}
		if !strings.Contains(rec.Body.String(), tc.wantBody) {
			t.Fatalf("expected body on %s to contain %q", tc.path, tc.wantBody)
		}
	}

	// API and system routes are never shadowed by the UI handler.
	rec := doJSONRequest(handler, http.MethodGet, "/healthz", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected 200 JSON on /healthz, got %d (%s)", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = doJSONRequest(handler, http.MethodGet, "/openapi.yaml", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "application/yaml") {
		t.Fatalf("expected 200 YAML on /openapi.yaml, got %d (%s)", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = doJSONRequest(handler, http.MethodGet, "/api/v1/auth/me", "", nil)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected 401 JSON on /api/v1/auth/me, got %d (%s)", rec.Code, rec.Header().Get("Content-Type"))
	}

	rec = doJSONRequest(handler, http.MethodGet, "/api/v1/public/status/demo", "", nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected 404 JSON on /api/v1/public/status/demo, got %d (%s)", rec.Code, rec.Header().Get("Content-Type"))
	}
}
