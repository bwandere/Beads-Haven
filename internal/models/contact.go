package models

import "time"

type ContactMessage struct {
	ID          int       `json:"id"`
	Name        string    `json:"name"`
	ContactInfo string    `json:"contact_info"`
	InquiryType string    `json:"inquiry_type"`
	Message     string    `json:"message"`
	ImageURL    string    `json:"image_url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}
