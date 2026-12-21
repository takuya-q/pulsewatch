package httpapi

import (
	"net/http"

	"github.com/takuya-q/pulsewatch/internal/domain"
)

const (
	defaultChecksLimit    = 50
	maxChecksLimit        = 200
	defaultIncidentsLimit = 20
	maxIncidentsLimit     = 100
)

func (s *Server) handleListMonitors(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	monitors, err := s.store.ListMonitorsByUser(r.Context(), userID)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, monitors)
}

func (s *Server) handleCreateMonitor(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var in domain.CreateMonitorInput
	if err := decodeJSON(r, &in); err != nil {
		s.handleDomainError(w, err)
		return
	}
	domain.ApplyCreateDefaults(&in)
	if err := domain.ValidateCreateMonitor(in, s.allowPrivateIPs); err != nil {
		s.handleDomainError(w, err)
		return
	}

	monitor, err := s.store.CreateMonitor(r.Context(), userID, in)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, monitor)
}

func (s *Server) handleGetMonitor(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	monitorID, err := parseIDParam(r, "id")
	if err != nil {
		s.handleDomainError(w, err)
		return
	}

	monitor, err := s.store.GetMonitorByID(r.Context(), userID, monitorID)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, monitor)
}

func (s *Server) handleUpdateMonitor(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	monitorID, err := parseIDParam(r, "id")
	if err != nil {
		s.handleDomainError(w, err)
		return
	}

	var in domain.UpdateMonitorInput
	if err := decodeJSON(r, &in); err != nil {
		s.handleDomainError(w, err)
		return
	}
	if err := domain.ValidateUpdateMonitor(in, s.allowPrivateIPs); err != nil {
		s.handleDomainError(w, err)
		return
	}

	monitor, err := s.store.UpdateMonitor(r.Context(), userID, monitorID, in)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, monitor)
}

func (s *Server) handleDeleteMonitor(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	monitorID, err := parseIDParam(r, "id")
	if err != nil {
		s.handleDomainError(w, err)
		return
	}

	if err := s.store.DeleteMonitor(r.Context(), userID, monitorID); err != nil {
		s.handleDomainError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListChecks(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	monitorID, err := parseIDParam(r, "id")
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	limit, err := parseLimitParam(r, defaultChecksLimit, maxChecksLimit)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}

	checks, err := s.store.ListChecks(r.Context(), userID, monitorID, limit)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, checks)
}

func (s *Server) handleListIncidents(w http.ResponseWriter, r *http.Request) {
	userID, ok := userIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	monitorID, err := parseIDParam(r, "id")
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	limit, err := parseLimitParam(r, defaultIncidentsLimit, maxIncidentsLimit)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}

	incidents, err := s.store.ListIncidents(r.Context(), userID, monitorID, limit)
	if err != nil {
		s.handleDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, incidents)
}
