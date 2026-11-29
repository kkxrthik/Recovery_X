package errors

import (
	"encoding/json"
	"fmt"
	"net/http"
)

type AppError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Details string `json:"details,omitempty"`
}

func (e AppError) Error() string {
	if e.Details != "" {
		return fmt.Sprintf("[%d] %s: %s", e.Code, e.Message, e.Details)
	}
	return fmt.Sprintf("[%d] %s", e.Code, e.Message)
}

func (e AppError) Is(target error) bool {
	if target == nil {
		return false
	}
	switch t := target.(type) {
	case AppError:
		if e.Code != t.Code {
			return false
		}
		if t.Message != "" && e.Message != t.Message {
			return false
		}
		return true
	case *AppError:
		if t == nil {
			return false
		}
		if e.Code != t.Code {
			return false
		}
		if t.Message != "" && e.Message != t.Message {
			return false
		}
		return true
	default:
		return false
	}
}

func New(code int, message, details string) *AppError {
	return &AppError{
		Code:    code,
		Message: message,
		Details: details,
	}
}

func NotFound(message, details string) *AppError {
	if message == "" {
		message = "Not Found"
	}
	return New(http.StatusNotFound, message, details)
}

func Unauthorized(message, details string) *AppError {
	if message == "" {
		message = "Unauthorized"
	}
	return New(http.StatusUnauthorized, message, details)
}

func InternalError(message, details string) *AppError {
	if message == "" {
		message = "Internal Server Error"
	}
	return New(http.StatusInternalServerError, message, details)
}

func BadRequest(message, details string) *AppError {
	if message == "" {
		message = "Bad Request"
	}
	return New(http.StatusBadRequest, message, details)
}

func Forbidden(message, details string) *AppError {
	if message == "" {
		message = "Forbidden"
	}
	return New(http.StatusForbidden, message, details)
}

func WriteJSON(w http.ResponseWriter, err AppError) {
	w.Header().Set("Content-Type", "application/json")
	code := err.Code
	if code == 0 {
		code = http.StatusInternalServerError
	}
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(err)
}
