package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"beads-haven/internal/db"
	"beads-haven/internal/handlers"
	"beads-haven/internal/httpjson"
	"beads-haven/internal/middleware"
)

func loadEnvFile(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	lines := strings.Split(string(data), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			k := strings.TrimSpace(parts[0])
			v := strings.TrimSpace(parts[1])
			v = strings.Trim(v, `"'`)
			if os.Getenv(k) == "" {
				os.Setenv(k, v)
			}
		}
	}
}

func requireDB(database *sql.DB, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if database == nil {
			httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
			return
		}
		next(w, r)
	}
}

func main() {
	loadEnvFile(".env")

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	jwtSecret := os.Getenv("JWT_SECRET")
	isDev := strings.ToLower(os.Getenv("DEV")) == "true"
	if jwtSecret == "" {
		if !isDev {
			log.Fatalf("FATAL: JWT_SECRET environment variable is required (or set DEV=true for development)")
		}
		log.Println("WARNING: JWT_SECRET is unset; using insecure fallback because DEV=true.")
	}

	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		dbURL = "postgres://postgres:postgres@localhost:5432/beads_haven?sslmode=disable"
	}

	var database *sql.DB
	var err error
	database, err = db.Connect(dbURL)
	if err != nil {
		log.Println("!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!")
		log.Printf("LOUD STARTUP WARNING: Database connection failed: %v", err)
		log.Println("Database is unavailable. All /api/* endpoints will return 503.")
		log.Println("Storefront will fall back to products.json; Admin operations will be disabled.")
		log.Println("!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!!")
		database = nil
	} else {
		defer database.Close()
		if err := db.RunMigrations(database); err != nil {
			log.Fatalf("FATAL: Database migration failed: %v", err)
		}
	}

	mux := http.NewServeMux()

	// Initialize Handlers
	prodHandler := &handlers.ProductHandler{DB: database}
	orderHandler := &handlers.OrderHandler{DB: database}
	authHandler := &handlers.AuthHandler{DB: database}
	uploadHandler := &handlers.UploadHandler{DB: database}
	reviewHandler := &handlers.ReviewHandler{DB: database}
	contactHandler := &handlers.ContactHandler{DB: database}

	// API Routes (Go 1.22+ routing)
	mux.HandleFunc("GET /api/products", requireDB(database, prodHandler.List))
	mux.HandleFunc("GET /api/products/{id}", requireDB(database, prodHandler.GetByID))

	mux.HandleFunc("POST /api/admin/products", requireDB(database, middleware.RequireAdmin(prodHandler.Create)))
	mux.HandleFunc("PUT /api/admin/products/{id}", requireDB(database, middleware.RequireAdmin(prodHandler.Update)))
	mux.HandleFunc("DELETE /api/admin/products/{id}", requireDB(database, middleware.RequireAdmin(prodHandler.Delete)))

	mux.HandleFunc("POST /api/admin/products/{id}/images", requireDB(database, middleware.RequireAdmin(uploadHandler.UploadImage)))
	mux.HandleFunc("DELETE /api/admin/products/{id}/images/{imageId}", requireDB(database, middleware.RequireAdmin(uploadHandler.DeleteImage)))
	mux.HandleFunc("PUT /api/admin/products/{id}/images/order", requireDB(database, middleware.RequireAdmin(uploadHandler.ReorderImages)))

	mux.HandleFunc("POST /api/orders", requireDB(database, middleware.RequireAuth(orderHandler.Create)))
	mux.HandleFunc("GET /api/orders/mine", requireDB(database, middleware.RequireAuth(orderHandler.ListMine)))
	mux.HandleFunc("GET /api/orders/{id}", requireDB(database, middleware.RequireAuth(orderHandler.GetByID)))

	mux.HandleFunc("GET /api/reviews", requireDB(database, reviewHandler.ListApproved))
	mux.HandleFunc("POST /api/reviews", requireDB(database, middleware.RequireAuth(reviewHandler.CreateGeneral)))
	mux.HandleFunc("POST /api/products/{id}/reviews", requireDB(database, middleware.RequireAuth(reviewHandler.CreateForProduct)))
	mux.HandleFunc("GET /api/admin/reviews", requireDB(database, middleware.RequireAdmin(reviewHandler.AdminList)))
	mux.HandleFunc("PUT /api/admin/reviews/{id}/approve", requireDB(database, middleware.RequireAdmin(reviewHandler.AdminApprove)))
	mux.HandleFunc("PUT /api/admin/reviews/{id}/reject", requireDB(database, middleware.RequireAdmin(reviewHandler.AdminReject)))
	mux.HandleFunc("DELETE /api/admin/reviews/{id}", requireDB(database, middleware.RequireAdmin(reviewHandler.AdminDelete)))

	mux.HandleFunc("POST /api/contact", requireDB(database, contactHandler.Create))
	mux.HandleFunc("GET /api/admin/contact-messages", requireDB(database, middleware.RequireAdmin(contactHandler.AdminList)))
	mux.HandleFunc("DELETE /api/admin/contact-messages/{id}", requireDB(database, middleware.RequireAdmin(contactHandler.AdminDelete)))

	mux.HandleFunc("POST /api/auth/register", requireDB(database, authHandler.Register))
	mux.HandleFunc("POST /api/auth/login", requireDB(database, authHandler.Login))
	mux.HandleFunc("GET /api/auth/me", requireDB(database, middleware.RequireAuth(authHandler.Me)))
	mux.HandleFunc("GET /api/admin/session", middleware.RequireAdmin(authHandler.Session))

	// Static Assets & Clean Page Routing (for local/dev or combined deploy)
	frontendDir := os.Getenv("FRONTEND_DIR")
	if frontendDir == "" {
		frontendDir = "frontend"
		if _, err := os.Stat(frontendDir); os.IsNotExist(err) {
			if _, err := os.Stat(filepath.Join("..", "frontend")); err == nil {
				frontendDir = filepath.Join("..", "frontend")
			} else {
				frontendDir = "."
			}
		}
	}

	fs := http.FileServer(http.Dir(frontendDir))

	// Root & Clean URL Router
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path

		// Clean routing aliases
		switch path {
		case "/", "/index.html":
			http.ServeFile(w, r, filepath.Join(frontendDir, "index.html"))
			return
		case "/bracelets":
			http.Redirect(w, r, "/shop.html?type=bracelets", http.StatusFound)
			return
		case "/necklaces":
			http.Redirect(w, r, "/shop.html?type=necklaces", http.StatusFound)
			return
		case "/rings":
			http.Redirect(w, r, "/shop.html?type=rings", http.StatusFound)
			return
		case "/bags":
			http.Redirect(w, r, "/shop.html?type=bags", http.StatusFound)
			return
		case "/fashion-accessories":
			http.Redirect(w, r, "/shop.html?type=fashion-accessories", http.StatusFound)
			return
		case "/art-decor":
			http.Redirect(w, r, "/shop.html?type=art-decor", http.StatusFound)
			return
		case "/sneakers", "/jerseys":
			http.Redirect(w, r, "/shop.html", http.StatusMovedPermanently)
			return
		case "/shop":
			http.ServeFile(w, r, filepath.Join(frontendDir, "shop.html"))
			return
		case "/cart":
			http.ServeFile(w, r, filepath.Join(frontendDir, "cart.html"))
			return
		case "/checkout":
			http.ServeFile(w, r, filepath.Join(frontendDir, "checkout.html"))
			return
		case "/about":
			http.Redirect(w, r, "/reviews.html", http.StatusMovedPermanently)
			return
		case "/reviews":
			http.ServeFile(w, r, filepath.Join(frontendDir, "reviews.html"))
			return
		case "/login":
			http.ServeFile(w, r, filepath.Join(frontendDir, "login.html"))
			return
		case "/register":
			http.ServeFile(w, r, filepath.Join(frontendDir, "register.html"))
			return
		case "/account":
			http.ServeFile(w, r, filepath.Join(frontendDir, "account.html"))
			return
		case "/contact":
			http.ServeFile(w, r, filepath.Join(frontendDir, "contact.html"))
			return
		case "/admin":
			http.ServeFile(w, r, filepath.Join(frontendDir, "admin.html"))
			return
		}

		if strings.HasPrefix(path, "/product/") {
			id := strings.TrimPrefix(path, "/product/")
			http.Redirect(w, r, "/product.html?id="+id, http.StatusFound)
			return
		}

		// Serve static files from /frontend
		targetPath := filepath.Join(frontendDir, path)
		if fi, err := os.Stat(targetPath); err == nil && !fi.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}

		// Fallback to 404 or index
		fs.ServeHTTP(w, r)
	})

	handlerWithCORS := middleware.EnableCORS(mux)

	addr := fmt.Sprintf(":%s", port)
	log.Printf("Beads Haven server listening on http://localhost%s", addr)
	if err := http.ListenAndServe(addr, handlerWithCORS); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}
