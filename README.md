# Beads Haven

E-commerce app for handmade beadwork and art. Backend is a Go API (deployable to Render), frontend is static HTML/CSS/JS (deployable to Vercel).

## Project Structure

```text
.
├── backend/                  # Go API (Render)
│   ├── cmd/server/main.go    # Server entrypoint, routes, optional static serving
│   ├── internal/
│   │   ├── db/               # DB connection + migrations runner
│   │   ├── handlers/         # Auth, products, orders, reviews, contact, uploads
│   │   ├── httpjson/         # JSON error helper
│   │   ├── middleware/       # JWT auth, admin guard, CORS
│   │   └── models/           # Data models
│   ├── migrations/           # Embedded SQL migrations
│   ├── Dockerfile            # Render/Docker build
│   ├── go.mod
│   └── go.sum
├── frontend/                 # Static frontend (Vercel)
│   ├── *.html                # Pages
│   ├── css/                  # Styles
│   ├── js/                   # API, auth, cart, UI modules
│   ├── assets/               # Images/uploads
│   ├── config.js             # API base config for deployed frontend
│   ├── vercel.json           # Vercel rewrites/clean URLs
│   └── products.json         # Storefront fallback data
├── docs/                     # Notes/screenshots
├── docker-compose.yml        # Local Postgres + API
├── render.yaml               # Render blueprint
└── .env.example
```

## Local Development

### 1) Environment
```bash
cp .env.example .env
```
Set `JWT_SECRET` and `DEV=true` for local dev.

### 2) Run with Docker (recommended)
```bash
docker compose up --build
```
API: `http://localhost:8080/api/products`

### 3) Run backend directly
From `backend/`:
```bash
cd backend
go run ./cmd/server
```
The server looks for `../frontend` or `FRONTEND_DIR` for local static serving.

### 4) Frontend static deploy config
For Vercel, set API base in `frontend/config.js`:
```js
window.__BEADS_HAVEN_API_BASE__ = 'https://your-render-service.onrender.com/api';
```

## Deploy

### Backend on Render
- Create a **Web Service** from this repo.
- Root/Docker settings: use `render.yaml`, or set:
  - Runtime: Docker
  - Dockerfile Path: `backend/Dockerfile`
  - Docker Build Context: `backend`
- Env vars:
  - `DATABASE_URL` - Render Postgres connection string
  - `JWT_SECRET` - strong secret (required when `DEV=false`)
  - `DEV=false`
  - `CORS_ORIGINS=https://your-vercel-app.vercel.app`
  - Optional Cloudinary: `CLOUDINARY_CLOUD_NAME`, `CLOUDINARY_API_KEY`, `CLOUDINARY_API_SECRET`
  - Optional persistent disk: mount and set `UPLOAD_DIR=/var/data/uploads`
- Health check: `/api/products`

### Frontend on Vercel
- Import repo in Vercel.
- Set **Root Directory** to `frontend`.
- Framework preset: `Other` (static).
- Build command: none. Output directory: `.` (or leave default for static; Vercel serves files in root dir).
- Update `frontend/config.js` with your Render API URL before deploy, or replace it during CI.
- `frontend/vercel.json` handles clean URLs/rewrites for product and static routes.

## Admin Authentication

Admin dashboard (`/admin.html`) requires admin login. Backend enforces admin role via JWT on `/api/admin/*` routes.

Default seeded admin (from migrations, change in production):
- Email: `admin@beadshaven.co.ke`
- Password: `admin123`

## Notes

- `JWT_SECRET` is required when `DEV!=true`.
- If DB is unavailable, API returns 503; storefront can fall back to `frontend/products.json`.
- Uploaded files are gitignored. For production, use Cloudinary or a Render persistent disk.
