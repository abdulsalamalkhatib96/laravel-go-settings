package settings

import "fmt"

// Validator is implemented by a settings struct or its pointer. Validation is
// run on defaults at Register, on reads, and before writes. Implementations
// must be deterministic, side-effect-free and safe for concurrent calls.
type Validator interface {
	Validate() error
}

// FieldError contains only a declared setting name and a stable failure code.
// The original parser/codec error and rejected value are never retained.
type FieldError struct {
	Field string `json:"field,omitempty"`
	Code  string `json:"code"`
	cause error
}

func (e *FieldError) Error() string {
	if e.Field == "" {
		return fmt.Sprintf("settings: %s", e.Code)
	}
	return fmt.Sprintf("settings: %s (%s)", e.Field, e.Code)
}

func (e *FieldError) Unwrap() error { return e.cause }

func fieldFailure(field, code string, cause error) error {
	return &FieldError{Field: field, Code: code, cause: cause}
}

// Violation describes a declared rule, never a rejected value or arbitrary
// application error message. An empty Field denotes a group-level constraint.
type Violation struct {
	Field string `json:"field,omitempty"`
	Code  string `json:"code"`
}

type ValidationError struct {
	Violations []Violation `json:"violations"`
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("settings: validation failed (%d rules)", len(e.Violations))
}

func (e *ValidationError) Unwrap() error { return ErrInvalidValue }

func (d *Definition[T]) hasValidation() bool {
	if d.validate != nil || len(d.rules) != 0 {
		return true
	}
	var v T
	if _, ok := any(&v).(Validator); ok {
		return true
	}
	_, ok := any(v).(Validator)
	return ok
}

func (d *Definition[T]) check(v T) error {
	var failures []Violation
	// A pointer's method set includes value-receiver methods. Call only once.
	if validator, ok := any(&v).(Validator); ok {
		if validator.Validate() != nil {
			failures = append(failures, Violation{Code: "validate"})
		}
	} else if validator, ok := any(v).(Validator); ok {
		if validator.Validate() != nil {
			failures = append(failures, Violation{Code: "validate"})
		}
	}
	if d.validate != nil && d.validate(v) != nil {
		failures = append(failures, Violation{Code: "validator"})
	}
	for _, rule := range d.rules {
		if !rule.valid(v) {
			failures = append(failures, Violation{Field: rule.field, Code: rule.code})
		}
	}
	if len(failures) != 0 {
		return &ValidationError{Violations: failures}
	}
	return nil
}
