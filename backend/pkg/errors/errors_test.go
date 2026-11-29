package errors

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAppError_Error(t *testing.T) {
	err := New(http.StatusBadRequest, "Invalid input", "field 'name' is required")
	expected := "[400] Invalid input: field 'name' is required"
	if err.Error() != expected {
		t.Fatalf("expected %q, got %q", expected, err.Error())
	}

	errSimple := New(http.StatusNotFound, "Resource not found", "")
	expectedSimple := "[404] Resource not found"
	if errSimple.Error() != expectedSimple {
		t.Fatalf("expected %q, got %q", expectedSimple, errSimple.Error())
	}
}

func TestAppError_Is(t *testing.T) {
	err1 := NotFound("Not Found", "missing item")
	err2 := NotFound("Not Found", "")
	err3 := BadRequest("Bad Request", "")

	if !errors.Is(err1, err2) {
		t.Error("expected err1 to match err2 by status code and message")
	}
	if errors.Is(err1, err3) {
		t.Error("expected err1 not to match err3")
	}
}

func TestConstructors(t *testing.T) {
	tests := []struct {
		err      *AppError
		wantCode int
	}{
		{NotFound("", ""), http.StatusNotFound},
		{Unauthorized("", ""), http.StatusUnauthorized},
		{InternalError("", ""), http.StatusInternalServerError},
		{BadRequest("", ""), http.StatusBadRequest},
		{Forbidden("", ""), http.StatusForbidden},
	}

	for _, tt := range tests {
		if tt.err.Code != tt.wantCode {
			t.Errorf("expected code %d, got %d", tt.wantCode, tt.err.Code)
		}
	}
}

func TestWriteJSON(t *testing.T) {
	rec := httptest.NewRecorder()
	appErr := AppError{
		Code:    http.StatusNotFound,
		Message: "Item not found",
		Details: "id=123",
	}

	WriteJSON(rec, appErr)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected status %d, got %d", http.StatusNotFound, rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json, got %q", ct)
	}

	body := rec.Body.String()
	if !strings.Contains(body, "Item not found") {
		t.Fatalf("expected body to contain message, got %s", body)
	}
}
