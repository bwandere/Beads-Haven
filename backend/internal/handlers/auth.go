package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"beads-haven/internal/httpjson"
	"beads-haven/internal/middleware"
	"beads-haven/internal/models"

	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	DB          *sql.DB
	rateMu      sync.Mutex
	rateBuckets map[string][]time.Time
}

func (h *AuthHandler) allowRate(key string, limit int, window time.Duration) bool {
	h.rateMu.Lock()
	defer h.rateMu.Unlock()
	if h.rateBuckets == nil {
		h.rateBuckets = make(map[string][]time.Time)
	}
	now := time.Now()
	cutoff := now.Add(-window)
	events := h.rateBuckets[key][:0]
	for _, t := range h.rateBuckets[key] {
		if t.After(cutoff) {
			events = append(events, t)
		}
	}
	if len(events) >= limit {
		h.rateBuckets[key] = events
		return false
	}
	h.rateBuckets[key] = append(events, now)
	return true
}

func (h *AuthHandler) Register(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	if !h.allowRate("register:"+r.RemoteAddr, 10, time.Minute) {
		httpjson.WriteError(w, http.StatusTooManyRequests, "Too many registration attempts. Please try again later.")
		return
	}

	var req models.AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}

	req.Name = strings.TrimSpace(req.Name)
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Name == "" || req.Email == "" || req.Password == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Name, email, and password are required")
		return
	}
	if len(req.Password) < 8 {
		httpjson.WriteError(w, http.StatusBadRequest, "Password must be at least 8 characters")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Error hashing password")
		return
	}

	var id int
	err = h.DB.QueryRow(`
		INSERT INTO users (name, email, password_hash, role)
		VALUES ($1, $2, $3, 'user')
		RETURNING id
	`, req.Name, req.Email, string(hash)).Scan(&id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") || strings.Contains(strings.ToLower(err.Error()), "unique") {
			httpjson.WriteError(w, http.StatusConflict, "Email already registered")
			return
		}
		httpjson.WriteError(w, http.StatusInternalServerError, "Failed to create account")
		return
	}

	token, err := middleware.GenerateToken(id, req.Email, "user")
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Failed to generate token")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(models.AuthResponse{
		Token: token,
		Role:  "user",
		Email: req.Email,
		Name:  req.Name,
		ID:    id,
	})
}

func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	if !h.allowRate("login:"+r.RemoteAddr, 15, time.Minute) {
		httpjson.WriteError(w, http.StatusTooManyRequests, "Too many login attempts. Please try again later.")
		return
	}

	var req models.AuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid request payload")
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" || req.Password == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Email and password are required")
		return
	}

	var user models.User
	err := h.DB.QueryRow(`
		SELECT id, COALESCE(name, ''), email, password_hash, role, created_at
		FROM users
		WHERE email = $1
	`, req.Email).Scan(&user.ID, &user.Name, &user.Email, &user.PasswordHash, &user.Role, &user.CreatedAt)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)) != nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "Invalid email or password")
		return
	}

	token, err := middleware.GenerateToken(user.ID, user.Email, user.Role)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Failed to generate token")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.AuthResponse{
		Token: token,
		Role:  user.Role,
		Email: user.Email,
		Name:  user.Name,
		ID:    user.ID,
	})
}

func (h *AuthHandler) Session(w http.ResponseWriter, r *http.Request) {
	claims, ok := r.Context().Value(middleware.UserContextKey).(*middleware.Claims)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "Invalid session")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(models.AuthResponse{
		Role:  claims.Role,
		Email: claims.Email,
		ID:    claims.UserID,
	})
}

func (h *AuthHandler) Me(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	claims, ok := r.Context().Value(middleware.UserContextKey).(*middleware.Claims)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "Invalid session")
		return
	}

	var user models.User
	err := h.DB.QueryRow(`SELECT id, COALESCE(name, ''), email, role, created_at FROM users WHERE id = $1`, claims.UserID).
		Scan(&user.ID, &user.Name, &user.Email, &user.Role, &user.CreatedAt)
	if err != nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "User not found")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(user)
}
