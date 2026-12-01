package handlers

import (
	"bytes"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"beads-haven/internal/httpjson"
	"beads-haven/internal/models"
)

type ContactHandler struct {
	DB *sql.DB
}

func saveUploadedAsset(file multipart.File, fh *multipart.FileHeader, folder, prefix string) (string, error) {
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
		return "", fmt.Errorf("invalid file format")
	}
	buf := make([]byte, 512)
	n, _ := file.Read(buf)
	sniff := http.DetectContentType(buf[:n])
	if sniff != "image/jpeg" && sniff != "image/png" && sniff != "image/webp" {
		return "", fmt.Errorf("invalid image content")
	}
	if seeker, ok := file.(io.Seeker); ok {
		seeker.Seek(0, io.SeekStart)
	}

	if cloudName, apiKey, apiSecret, ok := cloudinaryCredentials(); ok {
		return uploadToCloudinaryFolder(file, fh.Filename, folder, cloudName, apiKey, apiSecret)
	}

	if err := os.MkdirAll(filepath.Join("frontend", "assets", "uploads", folder), 0755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%d%s", prefix, time.Now().UnixNano(), ext)
	dest := filepath.Join("frontend", "assets", "uploads", folder, name)
	out, err := os.Create(dest)
	if err != nil {
		return "", err
	}
	defer out.Close()
	if _, err := io.Copy(out, file); err != nil {
		return "", err
	}
	return "/assets/uploads/" + folder + "/" + name, nil
}

func uploadToCloudinaryFolder(file multipart.File, filename, folder, cloudName, apiKey, apiSecret string) (string, error) {
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	sigStr := fmt.Sprintf("folder=%s&timestamp=%s%s", folder, timestamp, apiSecret)
	h := sha1.New()
	h.Write([]byte(sigStr))
	signature := hex.EncodeToString(h.Sum(nil))
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(part, file); err != nil {
		return "", err
	}
	writer.WriteField("api_key", apiKey)
	writer.WriteField("timestamp", timestamp)
	writer.WriteField("signature", signature)
	writer.WriteField("folder", folder)
	writer.Close()
	endpoint := fmt.Sprintf("https://api.cloudinary.com/v1_1/%s/image/upload", cloudName)
	req, err := http.NewRequest("POST", endpoint, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var cloudRes CloudinaryResponse
	if err := json.NewDecoder(resp.Body).Decode(&cloudRes); err != nil {
		return "", err
	}
	if cloudRes.Error != nil {
		return "", fmt.Errorf(cloudRes.Error.Message)
	}
	if cloudRes.SecureURL == "" {
		return "", fmt.Errorf("no secure_url returned")
	}
	return cloudRes.SecureURL, nil
}

func destroyUploadedAsset(imageURL string) {
	if strings.HasPrefix(imageURL, "/assets/uploads/") {
		fn := filepath.Join("frontend", filepath.FromSlash(strings.TrimPrefix(imageURL, "/")))
		_ = os.Remove(fn)
		return
	}
	if cloudName, apiKey, apiSecret, ok := cloudinaryCredentials(); ok {
		_ = destroyCloudinaryImage(imageURL, cloudName, apiKey, apiSecret)
	}
}

func (h *ContactHandler) Create(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8*1024*1024)
	contentType := r.Header.Get("Content-Type")
	var name, contactInfo, inquiryType, message, imageURL string

	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(8 * 1024 * 1024); err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "Invalid form data")
			return
		}
		name = strings.TrimSpace(r.FormValue("name"))
		contactInfo = strings.TrimSpace(r.FormValue("contact_info"))
		if contactInfo == "" {
			contactInfo = strings.TrimSpace(r.FormValue("email"))
		}
		inquiryType = strings.TrimSpace(r.FormValue("inquiry_type"))
		message = strings.TrimSpace(r.FormValue("message"))
		if f, fh, err := r.FormFile("image"); err == nil {
			defer f.Close()
			if fh.Size > 5*1024*1024 {
				httpjson.WriteError(w, http.StatusBadRequest, "Image exceeds 5MB")
				return
			}
			url, err := saveUploadedAsset(f, fh, "contact", "inspo")
			if err != nil {
				httpjson.WriteError(w, http.StatusBadRequest, "Failed to upload image: "+err.Error())
				return
			}
			imageURL = url
		}
	} else {
		var req struct{ Name, ContactInfo, Email, InquiryType, Message string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			httpjson.WriteError(w, http.StatusBadRequest, "Invalid request payload")
			return
		}
		name, contactInfo, inquiryType, message = strings.TrimSpace(req.Name), strings.TrimSpace(req.ContactInfo), strings.TrimSpace(req.InquiryType), strings.TrimSpace(req.Message)
		if contactInfo == "" {
			contactInfo = strings.TrimSpace(req.Email)
		}
	}

	if name == "" || contactInfo == "" || message == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Name, contact info, and message are required")
		return
	}
	if inquiryType == "" {
		inquiryType = "general"
	}
	allowed := map[string]bool{"custom-order": true, "delivery": true, "wholesale": true, "general": true}
	if !allowed[inquiryType] {
		inquiryType = "general"
	}

	var msg models.ContactMessage
	err := h.DB.QueryRow(`
		INSERT INTO contact_messages (name, contact_info, inquiry_type, message, image_url)
		VALUES ($1,$2,$3,$4,NULLIF($5,''))
		RETURNING id, name, contact_info, inquiry_type, message, COALESCE(image_url,''), created_at
	`, name, contactInfo, inquiryType, message, imageURL).Scan(&msg.ID, &msg.Name, &msg.ContactInfo, &msg.InquiryType, &msg.Message, &msg.ImageURL, &msg.CreatedAt)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Failed to save message")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(msg)
}

func (h *ContactHandler) AdminList(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	rows, err := h.DB.Query(`SELECT id, name, contact_info, inquiry_type, message, COALESCE(image_url,''), created_at FROM contact_messages ORDER BY created_at DESC LIMIT 200`)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Database error")
		return
	}
	defer rows.Close()
	msgs := []models.ContactMessage{}
	for rows.Next() {
		var m models.ContactMessage
		if err := rows.Scan(&m.ID, &m.Name, &m.ContactInfo, &m.InquiryType, &m.Message, &m.ImageURL, &m.CreatedAt); err == nil {
			msgs = append(msgs, m)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(msgs)
}

func (h *ContactHandler) AdminDelete(w http.ResponseWriter, r *http.Request) {
	if h.DB == nil {
		httpjson.WriteError(w, http.StatusServiceUnavailable, "Database unavailable")
		return
	}
	id := r.PathValue("id")
	var imageURL string
	err := h.DB.QueryRow(`DELETE FROM contact_messages WHERE id=$1 RETURNING COALESCE(image_url,'')`, id).Scan(&imageURL)
	if err == sql.ErrNoRows {
		httpjson.WriteError(w, http.StatusNotFound, "Message not found")
		return
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "Failed to delete message")
		return
	}
	if imageURL != "" {
		destroyUploadedAsset(imageURL)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"success": true})
}
