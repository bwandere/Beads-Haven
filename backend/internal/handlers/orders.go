package handlers

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"strings"
	"time"

	"beads-haven/internal/httpjson"
	"beads-haven/internal/middleware"
	"beads-haven/internal/models"
)

type OrderHandler struct {
	DB *sql.DB
}

func (h *OrderHandler) Create(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	claims, ok := r.Context().Value(middleware.UserContextKey).(*middleware.Claims)
	if !ok || claims.UserID == 0 {
		httpjson.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	var req models.Order
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid order payload")
		return
	}

	req.CustomerName = strings.TrimSpace(req.CustomerName)
	req.CustomerPhone = strings.TrimSpace(req.CustomerPhone)
	req.CustomerEmail = strings.ToLower(strings.TrimSpace(req.CustomerEmail))
	req.DeliveryLocation = strings.TrimSpace(req.DeliveryLocation)
	req.PaymentMethod = strings.TrimSpace(req.PaymentMethod)
	req.MpesaPhone = strings.TrimSpace(req.MpesaPhone)
	if req.CustomerEmail == "" {
		req.CustomerEmail = claims.Email
	}

	if req.CustomerName == "" || req.CustomerPhone == "" || req.DeliveryLocation == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Name, phone, and delivery location are required")
		return
	}
	if req.PaymentMethod != "mpesa" && req.PaymentMethod != "cod" {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid payment method")
		return
	}
	if req.PaymentMethod == "mpesa" && req.MpesaPhone == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "M-Pesa phone is required")
		return
	}
	if len(req.Items) == 0 {
		httpjson.WriteError(w, http.StatusBadRequest, "Order must contain at least one item")
		return
	}

	orderID := fmt.Sprintf("ORD-%d-%04d", time.Now().Year(), rand.Intn(10000))
	req.ID = orderID
	req.Status = "pending"
	req.UserID = &claims.UserID

	tx, err := h.DB.Begin()
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Transaction error")
		return
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
		INSERT INTO orders (id, user_id, customer_name, customer_phone, customer_email, delivery_location, payment_method, mpesa_phone, subtotal, delivery_fee, total_amount, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
	`, req.ID, req.UserID, req.CustomerName, req.CustomerPhone, req.CustomerEmail, req.DeliveryLocation, req.PaymentMethod, req.MpesaPhone, req.Subtotal, req.DeliveryFee, req.TotalAmount, req.Status)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to create order: %s", err.Error()))
		return
	}

	for _, item := range req.Items {
		if item.ProductID == "" || item.Quantity <= 0 || item.Price < 0 {
			httpjson.WriteError(w, http.StatusBadRequest, "Invalid order item")
			return
		}
		if _, err := tx.Exec(`
			INSERT INTO order_items (order_id, product_id, size, quantity, price)
			VALUES ($1, $2, $3, $4, $5)
		`, req.ID, item.ProductID, item.Size, item.Quantity, item.Price); err != nil {
			httpjson.WriteError(w, http.StatusInternalServerError, fmt.Sprintf("Failed to insert order item: %s", err.Error()))
			return
		}
	}

	if err := tx.Commit(); err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Failed to commit transaction")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"id":      orderID,
		"orderId": orderID,
		"message": "Order placed successfully",
	})
}

func (h *OrderHandler) GetByID(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	claims, ok := r.Context().Value(middleware.UserContextKey).(*middleware.Claims)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	id := r.PathValue("id")
	if id == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Order ID required")
		return
	}

	var ord models.Order
	err := h.DB.QueryRow(`
		SELECT id, user_id, customer_name, customer_phone, customer_email, delivery_location, 
		       payment_method, mpesa_phone, subtotal, delivery_fee, total_amount, status, created_at
		FROM orders
		WHERE id = $1
	`, id).Scan(
		&ord.ID, &ord.UserID, &ord.CustomerName, &ord.CustomerPhone, &ord.CustomerEmail, &ord.DeliveryLocation,
		&ord.PaymentMethod, &ord.MpesaPhone, &ord.Subtotal, &ord.DeliveryFee, &ord.TotalAmount, &ord.Status, &ord.CreatedAt,
	)
	if err == sql.ErrNoRows {
		httpjson.WriteError(w, http.StatusNotFound, "Order not found")
		return
	} else if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Database error")
		return
	}

	if claims.Role != "admin" && (ord.UserID == nil || *ord.UserID != claims.UserID) {
		httpjson.WriteError(w, http.StatusForbidden, "You do not have access to this order")
		return
	}

	rows, err := h.DB.Query(`SELECT product_id, size, quantity, price FROM order_items WHERE order_id = $1`, id)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it models.OrderItem
			if err := rows.Scan(&it.ProductID, &it.Size, &it.Quantity, &it.Price); err == nil {
				ord.Items = append(ord.Items, it)
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ord)
}

func (h *OrderHandler) ListMine(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	claims, ok := r.Context().Value(middleware.UserContextKey).(*middleware.Claims)
	if !ok {
		httpjson.WriteError(w, http.StatusUnauthorized, "Authentication required")
		return
	}

	rows, err := h.DB.Query(`
		SELECT id, user_id, customer_name, customer_phone, customer_email, delivery_location, 
		       payment_method, mpesa_phone, subtotal, delivery_fee, total_amount, status, created_at
		FROM orders
		WHERE user_id = $1
		ORDER BY created_at DESC
	`, claims.UserID)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Database error")
		return
	}
	defer rows.Close()

	orders := []models.Order{}
	for rows.Next() {
		var ord models.Order
		if err := rows.Scan(&ord.ID, &ord.UserID, &ord.CustomerName, &ord.CustomerPhone, &ord.CustomerEmail, &ord.DeliveryLocation,
			&ord.PaymentMethod, &ord.MpesaPhone, &ord.Subtotal, &ord.DeliveryFee, &ord.TotalAmount, &ord.Status, &ord.CreatedAt); err != nil {
			httpjson.WriteError(w, http.StatusInternalServerError, "Error scanning order")
			return
		}
		orders = append(orders, ord)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(orders)
}
