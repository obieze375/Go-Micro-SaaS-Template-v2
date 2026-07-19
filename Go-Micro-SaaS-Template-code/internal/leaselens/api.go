package leaselens

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/aws/aws-lambda-go/events"
)

type Upload struct {
	LeaseID     string `json:"leaseId"`
	AccessToken string `json:"accessToken"`
	UploadURL   string `json:"uploadUrl"`
	ExpiresIn   int    `json:"expiresIn"`
}

type APIBackend interface {
	CreateUpload(context.Context, UploadRequest) (Upload, error)
	QueueAnalysis(context.Context, string, string) (Lease, error)
	GetLease(context.Context, string, string) (Lease, error)
	DeleteLease(context.Context, string, string) error
}

type API struct {
	backend APIBackend
	logger  *slog.Logger
}

func NewAPI(backend APIBackend, logger *slog.Logger) *API {
	return &API{backend: backend, logger: logger}
}

func (a *API) Handle(ctx context.Context, event events.APIGatewayV2HTTPRequest) (events.APIGatewayV2HTTPResponse, error) {
	switch event.RouteKey {
	case "GET /health":
		return response(http.StatusOK, map[string]any{"ok": true, "service": "leaselens-api"}), nil
	case "POST /leases/uploads":
		var input UploadRequest
		if err := json.Unmarshal([]byte(event.Body), &input); err != nil || input.Normalize() != nil {
			return apiError(http.StatusBadRequest, "Provide a PDF or text lease and a US state."), nil
		}
		upload, err := a.backend.CreateUpload(ctx, input)
		if err != nil {
			return a.handleError(err)
		}
		return response(http.StatusCreated, upload), nil
	case "POST /leases/{leaseId}/analysis":
		lease, err := a.backend.QueueAnalysis(ctx, event.PathParameters["leaseId"], token(event))
		if err != nil {
			return a.handleError(err)
		}
		return response(http.StatusAccepted, lease), nil
	case "GET /leases/{leaseId}":
		lease, err := a.backend.GetLease(ctx, event.PathParameters["leaseId"], token(event))
		if err != nil {
			return a.handleError(err)
		}
		return response(http.StatusOK, lease), nil
	case "DELETE /leases/{leaseId}":
		if err := a.backend.DeleteLease(ctx, event.PathParameters["leaseId"], token(event)); err != nil {
			return a.handleError(err)
		}
		return events.APIGatewayV2HTTPResponse{StatusCode: http.StatusNoContent}, nil
	default:
		return apiError(http.StatusNotFound, "Route not found."), nil
	}
}

func (a *API) handleError(err error) (events.APIGatewayV2HTTPResponse, error) {
	switch {
	case errors.Is(err, ErrNotFound):
		return apiError(http.StatusNotFound, "Lease not found."), nil
	case errors.Is(err, ErrUnauthorized):
		return apiError(http.StatusForbidden, "Invalid lease access token."), nil
	case errors.Is(err, ErrInvalidInput):
		return apiError(http.StatusBadRequest, err.Error()), nil
	default:
		a.logger.Error("lease API request failed", "error", err)
		return apiError(http.StatusInternalServerError, "The request could not be completed."), nil
	}
}

func token(event events.APIGatewayV2HTTPRequest) string {
	return event.Headers["x-lease-token"]
}

func apiError(status int, message string) events.APIGatewayV2HTTPResponse {
	return response(status, map[string]string{"error": message})
}

func response(status int, body any) events.APIGatewayV2HTTPResponse {
	encoded, _ := json.Marshal(body)
	return events.APIGatewayV2HTTPResponse{
		StatusCode: status,
		Headers:    map[string]string{"content-type": "application/json"},
		Body:       string(encoded),
	}
}
