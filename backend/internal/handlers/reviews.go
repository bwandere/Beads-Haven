package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"beads-haven/internal/httpjson"
	"beads-haven/internal/middleware"
	"beads-haven/internal/models"
)

type ReviewHandler struct {
	DB *sql.DB
}

func (h *ReviewHandler) recalcProductStats(tx *sql.Tx, productID string) error {
	_, err := tx.Exec(`
		UPDATE products p
		SET rating = COALESCE((SELECT ROUND(AVG(rating)::numeric,1) FROM reviews r WHERE r.product_id = p.id AND r.is_approved = TRUE), 0),
		    reviews = COALESCE((SELECT COUNT(*) FROM reviews r WHERE r.product_id = p.id AND r.is_approved = TRUE), 0),
		    updated_at = CURRENT_TIMESTAMP
		WHERE p.id = $1
	`, productID)
	return err
}

func (h *ReviewHandler) ListApproved(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil { httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable"); return }
	rows, err := h.DB.Query(`
		SELECT r.id, r.product_id, r.user_id, COALESCE(u.name,''), r.rating, r.comment, COALESCE(r.image_url,''), r.is_approved, r.created_at, r.updated_at
		FROM reviews r JOIN users u ON u.id = r.user_id
		WHERE r.is_approved = TRUE
		ORDER BY r.created_at DESC LIMIT 100`)
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Database error"); return }
	defer rows.Close()
	reviews := []models.Review{}
	for rows.Next() {
		var rv models.Review
		if err := rows.Scan(&rv.ID, &rv.ProductID, &rv.UserID, &rv.UserName, &rv.Rating, &rv.Comment, &rv.ImageURL, &rv.IsApproved, &rv.CreatedAt, &rv.UpdatedAt); err == nil {
			reviews = append(reviews, rv)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(reviews)
}

func (h *ReviewHandler) saveReview(w http.ResponseWriter, r *http.Request, productID *string) {
	if h.DB == nil { httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable"); return }
	claims, ok := r.Context().Value(middleware.UserContextKey).(*middleware.Claims)
	if !ok { httpjson.WriteError(w, http.StatusUnauthorized, "Authentication required"); return }

	var rating int
	var comment, imageURL string
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, 8*1024*1024)
		if err := r.ParseMultipartForm(8 * 1024 * 1024); err != nil { httpjson.WriteError(w, http.StatusBadRequest, "Invalid form data"); return }
		rating, _ = strconv.Atoi(r.FormValue("rating"))
		comment = strings.TrimSpace(r.FormValue("comment"))
		if f, fh, err := r.FormFile("image"); err == nil {
			defer f.Close()
			if fh.Size > 5*1024*1024 { httpjson.WriteError(w, http.StatusBadRequest, "Image exceeds 5MB"); return }
			url, err := saveUploadedAsset(f, fh, "reviews", "review")
			if err != nil { httpjson.WriteError(w, http.StatusBadRequest, "Failed to upload image: "+err.Error()); return }
			imageURL = url
		}
	} else {
		var req struct { Rating int `json:"rating"`; Comment string `json:"comment"` }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil { httpjson.WriteError(w, http.StatusBadRequest, "Invalid request payload"); return }
		rating, comment = req.Rating, strings.TrimSpace(req.Comment)
	}

	if rating < 1 || rating > 5 { httpjson.WriteError(w, http.StatusBadRequest, "Rating must be between 1 and 5"); return }
	if comment == "" { httpjson.WriteError(w, http.StatusBadRequest, "Comment is required"); return }

	tx, err := h.DB.Begin()
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Transaction error"); return }
	defer tx.Rollback()

	if productID != nil {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM products WHERE id=$1)`, *productID).Scan(&exists); err != nil || !exists {
			httpjson.WriteError(w, http.StatusNotFound, "Product not found"); return
		}
		var reviewID int
		err = tx.QueryRow(`
			INSERT INTO reviews (product_id, user_id, rating, comment, image_url, is_approved)
			VALUES ($1,$2,$3,$4,NULLIF($5,''),TRUE)
			ON CONFLICT (product_id, user_id) DO UPDATE
			SET rating=EXCLUDED.rating, comment=EXCLUDED.comment, image_url=COALESCE(NULLIF(EXCLUDED.image_url,''), reviews.image_url), is_approved=TRUE, updated_at=CURRENT_TIMESTAMP
			RETURNING id
		`, *productID, claims.UserID, rating, comment, imageURL).Scan(&reviewID)
		if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to save review"); return }
		if err := h.recalcProductStats(tx, *productID); err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to update product rating"); return }
		if err := tx.Commit(); err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to commit review"); return }
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{"id": reviewID, "message": "Review submitted"})
		return
	}

	var reviewID int
	err = tx.QueryRow(`
		INSERT INTO reviews (product_id, user_id, rating, comment, image_url, is_approved)
		VALUES (NULL,$1,$2,$3,NULLIF($4,''),TRUE)
		RETURNING id
	`, claims.UserID, rating, comment, imageURL).Scan(&reviewID)
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to save review"); return }
	if err := tx.Commit(); err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to commit review"); return }
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]any{"id": reviewID, "message": "Review submitted"})
}

func (h *ReviewHandler) CreateForProduct(w http.ResponseWriter, r *http.Request) {
	productID := r.PathValue("id")
	if productID == "" { httpjson.WriteError(w, http.StatusBadRequest, "Product ID required"); return }
	h.saveReview(w, r, &productID)
}

func (h *ReviewHandler) CreateGeneral(w http.ResponseWriter, r *http.Request) {
	h.saveReview(w, r, nil)
}

func (h *ReviewHandler) AdminList(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil { httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable"); return }
	rows, err := h.DB.Query(`
		SELECT r.id, r.product_id, r.user_id, COALESCE(u.name,''), r.rating, r.comment, COALESCE(r.image_url,''), r.is_approved, r.created_at, r.updated_at
		FROM reviews r JOIN users u ON u.id=r.user_id ORDER BY r.created_at DESC LIMIT 200`)
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Database error"); return }
	defer rows.Close()
	reviews := []models.Review{}
	for rows.Next() {
		var rv models.Review
		if err := rows.Scan(&rv.ID, &rv.ProductID, &rv.UserID, &rv.UserName, &rv.Rating, &rv.Comment, &rv.ImageURL, &rv.IsApproved, &rv.CreatedAt, &rv.UpdatedAt); err == nil { reviews = append(reviews, rv) }
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(reviews)
}

func (h *ReviewHandler) AdminApprove(w http.ResponseWriter, r *http.Request) {
	h.adminSetApproved(w, r, true)
}
func (h *ReviewHandler) AdminReject(w http.ResponseWriter, r *http.Request) {
	h.adminSetApproved(w, r, false)
}
func (h *ReviewHandler) adminSetApproved(w http.ResponseWriter, r *http.Request, approved bool) {
	if h.DB == nil { httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable"); return }
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil { httpjson.WriteError(w, http.StatusBadRequest, "Invalid review ID"); return }
	tx, err := h.DB.Begin()
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Transaction error"); return }
	defer tx.Rollback()
	var productID sql.NullString
	err = tx.QueryRow(`UPDATE reviews SET is_approved=$1, updated_at=CURRENT_TIMESTAMP WHERE id=$2 RETURNING product_id`, approved, id).Scan(&productID)
	if err == sql.ErrNoRows { httpjson.WriteError(w, http.StatusNotFound, "Review not found"); return }
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to update review"); return }
	if productID.Valid { if err := h.recalcProductStats(tx, productID.String); err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to update product rating"); return } }
	if err := tx.Commit(); err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to commit"); return }
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"success": true})
}

func (h *ReviewHandler) AdminDelete(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil { httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable"); return }
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil { httpjson.WriteError(w, http.StatusBadRequest, "Invalid review ID"); return }
	tx, err := h.DB.Begin()
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Transaction error"); return }
	defer tx.Rollback()
	var productID sql.NullString
	var imageURL string
	err = tx.QueryRow(`DELETE FROM reviews WHERE id=$1 RETURNING product_id, COALESCE(image_url,'')`, id).Scan(&productID, &imageURL)
	if err == sql.ErrNoRows { httpjson.WriteError(w, http.StatusNotFound, "Review not found"); return }
	if err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to delete review"); return }
	if productID.Valid { if err := h.recalcProductStats(tx, productID.String); err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to update product rating"); return } }
	if err := tx.Commit(); err != nil { httpjson.WriteError(w, http.StatusInternalServerError, "Failed to commit"); return }
	if imageURL != "" { destroyUploadedAsset(imageURL) }
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"success": true})
}
