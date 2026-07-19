package leaselens

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	StatusAwaitingUpload = "AWAITING_UPLOAD"
	StatusQueued         = "QUEUED"
	StatusProcessing     = "PROCESSING"
	StatusSucceeded      = "SUCCEEDED"
	StatusFailed         = "FAILED"
)

var (
	ErrNotFound     = errors.New("lease not found")
	ErrUnauthorized = errors.New("invalid lease access token")
	ErrInvalidInput = errors.New("invalid input")
)

type Lease struct {
	PK          string          `dynamodbav:"pk" json:"-"`
	SK          string          `dynamodbav:"sk" json:"-"`
	LeaseID     string          `dynamodbav:"leaseId" json:"leaseId"`
	Filename    string          `dynamodbav:"filename" json:"filename"`
	ContentType string          `dynamodbav:"contentType" json:"contentType"`
	ObjectKey   string          `dynamodbav:"objectKey" json:"-"`
	State       string          `dynamodbav:"state" json:"state"`
	Status      string          `dynamodbav:"status" json:"status"`
	TokenHash   string          `dynamodbav:"tokenHash" json:"-"`
	Result      json.RawMessage `dynamodbav:"result,omitempty" json:"result,omitempty"`
	Error       string          `dynamodbav:"error,omitempty" json:"error,omitempty"`
	CreatedAt   string          `dynamodbav:"createdAt" json:"createdAt"`
	UpdatedAt   string          `dynamodbav:"updatedAt" json:"updatedAt"`
	ExpiresAt   int64           `dynamodbav:"expiresAt" json:"expiresAt"`
}

type Analysis struct {
	Summary           string             `json:"summary"`
	OverallRisk       string             `json:"overallRisk"`
	RedFlags          []Finding          `json:"redFlags"`
	UnusualClauses    []Finding          `json:"unusualClauses"`
	MoneyTraps        []MoneyItem        `json:"moneyTraps"`
	RenterRights      []Finding          `json:"renterRights"`
	NegotiationPoints []NegotiationPoint `json:"negotiationPoints"`
	MoveOutChecklist  []string           `json:"moveOutChecklist"`
	Disclaimer        string             `json:"disclaimer"`
}

type Finding struct {
	Title       string `json:"title"`
	Explanation string `json:"explanation"`
	Quote       string `json:"quote,omitempty"`
	Severity    string `json:"severity,omitempty"`
}

type MoneyItem struct {
	Name      string `json:"name"`
	Amount    string `json:"amount"`
	Trigger   string `json:"trigger"`
	Clause    string `json:"clause,omitempty"`
	Frequency string `json:"frequency,omitempty"`
}

type NegotiationPoint struct {
	Clause            string `json:"clause"`
	Why               string `json:"why"`
	SuggestedLanguage string `json:"suggestedLanguage"`
}

type UploadRequest struct {
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	State       string `json:"state"`
}

func (r *UploadRequest) Normalize() error {
	r.Filename = strings.TrimSpace(r.Filename)
	r.ContentType = strings.ToLower(strings.TrimSpace(r.ContentType))
	r.State = strings.ToUpper(strings.TrimSpace(r.State))
	if r.Filename == "" || len(r.Filename) > 180 || r.State == "" || len(r.State) > 40 {
		return ErrInvalidInput
	}
	if r.ContentType != "application/pdf" && r.ContentType != "text/plain" {
		return ErrInvalidInput
	}
	return nil
}

func NewLease(id, filename, contentType, state, objectKey, tokenHash string, now time.Time, retentionDays int) Lease {
	timestamp := now.UTC().Format(time.RFC3339)
	return Lease{
		PK:          "LEASE#" + id,
		SK:          "METADATA",
		LeaseID:     id,
		Filename:    filename,
		ContentType: contentType,
		ObjectKey:   objectKey,
		State:       state,
		Status:      StatusAwaitingUpload,
		TokenHash:   tokenHash,
		CreatedAt:   timestamp,
		UpdatedAt:   timestamp,
		ExpiresAt:   now.Add(time.Duration(retentionDays) * 24 * time.Hour).Unix(),
	}
}
