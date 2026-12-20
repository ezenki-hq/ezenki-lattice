package datadashboard

import (
	"errors"
	"net"
	"strings"

	"gorm.io/gorm"
)

type operationError struct {
	Status        int
	Code, Message string
	Fields        map[string]string
	cause         error
}

func (e *operationError) Error() string {
	if e == nil {
		return "operation failed"
	}
	return e.Message
}
func (e *operationError) Unwrap() error { return e.cause }
func safeOperationError(err error) *operationError {
	if err == nil {
		return nil
	}
	var existing *operationError
	if errors.As(err, &existing) {
		return existing
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &operationError{Status: 404, Code: "not_found", Message: "The requested record was not found."}
	}
	if errors.Is(err, gorm.ErrDuplicatedKey) || errors.Is(err, gorm.ErrForeignKeyViolated) {
		return &operationError{Status: 409, Code: "constraint", Message: "A database constraint prevented this change."}
	}
	var network net.Error
	if errors.Is(err, net.ErrClosed) || errors.As(err, &network) {
		return &operationError{Status: 503, Code: "unavailable", Message: "The data store is temporarily unavailable."}
	}
	text := strings.ToLower(err.Error())
	if strings.Contains(text, "constraint") || strings.Contains(text, "duplicate") || strings.Contains(text, "unique") || strings.Contains(text, "foreign key") {
		return &operationError{Status: 409, Code: "constraint", Message: "A database constraint prevented this change."}
	}
	return &operationError{Status: 422, Code: "model_rejected", Message: "The model rejected this change."}
}
