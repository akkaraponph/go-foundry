// Package dto holds the HTTP request and response shapes for the user handlers.
package dto

import (
	"time"

	"golang-hexagonal-base/internal/modules/core/domain"
)

// CreateUserRequest is the body of POST /users.
type CreateUserRequest struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

// UserResponse is a user as returned to clients.
type UserResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// UserFromDomain maps a user to its response.
func UserFromDomain(user domain.User) UserResponse {
	return UserResponse{ID: user.ID, Name: user.Name, Email: user.Email, CreatedAt: user.CreatedAt}
}
