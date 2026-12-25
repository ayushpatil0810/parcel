package queue

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	DefaultQueue          = "default"
	DefaultPriority       = 5
	DefaultMaxAttempts    = 3
	DefaultTimeoutSeconds = 60
	MaxPayloadBytes       = 128 << 10
)

var namePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// ValidName reports whether a queue or job type name meets the storage contract.
func ValidName(name string) bool {
	return namePattern.MatchString(name)
}

// Submission describes a new job. Omitted values receive service defaults.
type Submission struct {
	Queue          string
	Type           string
	Payload        json.RawMessage
	Priority       *int
	RunAt          *time.Time
	MaxAttempts    *int
	TimeoutSeconds *int
	IdempotencyKey *string
}

// NormalizedSubmission is a validated submission with stable default values.
// A nil RunAt requests database time at insertion.
type NormalizedSubmission struct {
	Queue          string
	Type           string
	Payload        json.RawMessage
	Priority       int
	RunAt          *time.Time
	MaxAttempts    int
	TimeoutSeconds int
	IdempotencyKey *string `json:"-"`
}

// Normalize validates and canonicalizes the request before storage.
func (s Submission) Normalize() (NormalizedSubmission, error) {
	normalized := NormalizedSubmission{
		Queue:          s.Queue,
		Type:           s.Type,
		Priority:       defaultInt(s.Priority, DefaultPriority),
		MaxAttempts:    defaultInt(s.MaxAttempts, DefaultMaxAttempts),
		TimeoutSeconds: defaultInt(s.TimeoutSeconds, DefaultTimeoutSeconds),
	}
	if normalized.Queue == "" {
		normalized.Queue = DefaultQueue
	}
	switch {
	case !ValidName(normalized.Queue):
		return NormalizedSubmission{}, fmt.Errorf("%w: queue must be a valid name", ErrInvalid)
	case !ValidName(normalized.Type):
		return NormalizedSubmission{}, fmt.Errorf("%w: type must be a valid name", ErrInvalid)
	case normalized.Priority < 0 || normalized.Priority > 9:
		return NormalizedSubmission{}, fmt.Errorf("%w: priority must be between 0 and 9", ErrInvalid)
	case normalized.MaxAttempts < 1 || normalized.MaxAttempts > 25:
		return NormalizedSubmission{}, fmt.Errorf("%w: max_attempts must be between 1 and 25", ErrInvalid)
	case normalized.TimeoutSeconds < 1 || normalized.TimeoutSeconds > 3600:
		return NormalizedSubmission{}, fmt.Errorf("%w: timeout_seconds must be between 1 and 3600", ErrInvalid)
	}
	if s.IdempotencyKey != nil {
		key := *s.IdempotencyKey
		if err := ValidateIdempotencyKey(key); err != nil {
			return NormalizedSubmission{}, err
		}
		normalized.IdempotencyKey = &key
	}
	if s.RunAt != nil {
		runAt := s.RunAt.UTC().Truncate(time.Microsecond)
		if runAt.Year() < 1 || runAt.Year() > 9999 {
			return NormalizedSubmission{}, fmt.Errorf("%w: run_at is out of range", ErrInvalid)
		}
		normalized.RunAt = &runAt
	}

	payload, err := normalizePayload(s.Payload)
	if err != nil {
		return NormalizedSubmission{}, err
	}
	normalized.Payload = payload
	return normalized, nil
}

// ValidateIdempotencyKey checks a supplied submission or replay key.
func ValidateIdempotencyKey(key string) error {
	if key == "" || !utf8.ValidString(key) || utf8.RuneCountInString(key) > 128 || strings.ContainsRune(key, 0) {
		return fmt.Errorf("%w: idempotency_key must contain 1 to 128 valid characters", ErrInvalid)
	}
	return nil
}

// Fingerprint returns the stable SHA-256 digest of a normalized submission.
func (s NormalizedSubmission) Fingerprint() (string, error) {
	encoded, err := json.Marshal(s)
	if err != nil {
		return "", fmt.Errorf("marshal normalized submission: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

func normalizePayload(raw json.RawMessage) (json.RawMessage, error) {
	// Allow room for input whitespace while keeping decoding work bounded.
	if len(raw) > 2*MaxPayloadBytes {
		return nil, fmt.Errorf("%w: payload is too large", ErrInvalid)
	}
	if !utf8.Valid(raw) || !json.Valid(raw) {
		return nil, fmt.Errorf("%w: payload must be valid JSON", ErrInvalid)
	}
	var object map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&object); err != nil || object == nil {
		return nil, fmt.Errorf("%w: payload must be a JSON object", ErrInvalid)
	}
	encoded, err := json.Marshal(object)
	if err != nil {
		return nil, fmt.Errorf("marshal normalized payload: %w", err)
	}
	if len(encoded) > MaxPayloadBytes {
		return nil, fmt.Errorf("%w: normalized payload exceeds 128 KiB", ErrInvalid)
	}
	return encoded, nil
}

func defaultInt(value *int, fallback int) int {
	if value == nil {
		return fallback
	}
	return *value
}
