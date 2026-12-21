package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

type Store interface {
	Ping(ctx context.Context) error
	CreateUser(ctx context.Context, email, passwordHash, statusSlug string) (domain.User, error)
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	GetUserByID(ctx context.Context, id int64) (domain.User, error)
	CreateMonitor(ctx context.Context, userID int64, in domain.CreateMonitorInput) (domain.Monitor, error)
	ListMonitorsByUser(ctx context.Context, userID int64) ([]domain.MonitorSummary, error)
	GetMonitorByID(ctx context.Context, userID, monitorID int64) (domain.MonitorSummary, error)
	UpdateMonitor(ctx context.Context, userID, monitorID int64, in domain.UpdateMonitorInput) (domain.Monitor, error)
	DeleteMonitor(ctx context.Context, userID, monitorID int64) error
	ListChecks(ctx context.Context, userID, monitorID int64, limit int) ([]domain.CheckResult, error)
	ListIncidents(ctx context.Context, userID, monitorID int64, limit int) ([]domain.Incident, error)
	GetPublicStatus(ctx context.Context, slug string) (domain.PublicStatusPage, error)
}

type Server struct {
	store           Store
	jwt             *JWTManager
	allowPrivateIPs bool
	logger          *slog.Logger
	uiHandler       http.Handler
}

func NewServer(store Store, jwtSecret string, allowPrivateIPs bool, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		store:           store,
		jwt:             NewJWTManager(jwtSecret),
		allowPrivateIPs: allowPrivateIPs,
		logger:          logger,
	}
}

func (s *Server) SetUIHandler(h http.Handler) {
	s.uiHandler = h
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /openapi.yaml", s.handleOpenAPI)

	mux.HandleFunc("POST /api/v1/auth/register", s.handleRegister)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("GET /api/v1/auth/me", s.requireAuth(s.handleMe))

	mux.HandleFunc("GET /api/v1/monitors", s.requireAuth(s.handleListMonitors))
	mux.HandleFunc("POST /api/v1/monitors", s.requireAuth(s.handleCreateMonitor))
	mux.HandleFunc("GET /api/v1/monitors/{id}", s.requireAuth(s.handleGetMonitor))
	mux.HandleFunc("PATCH /api/v1/monitors/{id}", s.requireAuth(s.handleUpdateMonitor))
	mux.HandleFunc("DELETE /api/v1/monitors/{id}", s.requireAuth(s.handleDeleteMonitor))
	mux.HandleFunc("GET /api/v1/monitors/{id}/checks", s.requireAuth(s.handleListChecks))
	mux.HandleFunc("GET /api/v1/monitors/{id}/incidents", s.requireAuth(s.handleListIncidents))

	mux.HandleFunc("GET /api/v1/public/status/{slug}", s.handlePublicStatus)

	if s.uiHandler != nil {
		mux.Handle("/", s.uiHandler)
	}

	return s.recoverMiddleware(s.loggingMiddleware(mux))
}
