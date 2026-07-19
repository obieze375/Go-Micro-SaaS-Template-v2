package leaselens

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/aws/aws-lambda-go/events"
	"github.com/stretchr/testify/require"
)

type fakeBackend struct {
	upload Upload
	lease  Lease
	err    error
	token  string
}

func (f *fakeBackend) CreateUpload(context.Context, UploadRequest) (Upload, error) {
	return f.upload, f.err
}
func (f *fakeBackend) QueueAnalysis(_ context.Context, _ string, token string) (Lease, error) {
	f.token = token
	return f.lease, f.err
}
func (f *fakeBackend) GetLease(_ context.Context, _ string, token string) (Lease, error) {
	f.token = token
	return f.lease, f.err
}
func (f *fakeBackend) DeleteLease(_ context.Context, _ string, token string) error {
	f.token = token
	return f.err
}

func TestAPIHealth(t *testing.T) {
	api := NewAPI(&fakeBackend{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	result, err := api.Handle(context.Background(), events.APIGatewayV2HTTPRequest{RouteKey: "GET /health"})
	require.NoError(t, err)
	require.Equal(t, 200, result.StatusCode)
	require.JSONEq(t, `{"ok":true,"service":"leaselens-api"}`, result.Body)
}

func TestAPICreatesUpload(t *testing.T) {
	backend := &fakeBackend{upload: Upload{LeaseID: "lease-1", AccessToken: "secret", UploadURL: "https://upload"}}
	api := NewAPI(backend, slog.Default())
	result, err := api.Handle(context.Background(), events.APIGatewayV2HTTPRequest{
		RouteKey: "POST /leases/uploads",
		Body:     `{"filename":"lease.pdf","contentType":"application/pdf","state":"ny"}`,
	})
	require.NoError(t, err)
	require.Equal(t, 201, result.StatusCode)
	require.Contains(t, result.Body, `"leaseId":"lease-1"`)
	require.NotContains(t, result.Body, `"status"`)
}

func TestAPIRejectsUnsupportedDocument(t *testing.T) {
	api := NewAPI(&fakeBackend{}, slog.Default())
	result, err := api.Handle(context.Background(), events.APIGatewayV2HTTPRequest{
		RouteKey: "POST /leases/uploads",
		Body:     `{"filename":"lease.docx","contentType":"application/vnd.openxmlformats-officedocument.wordprocessingml.document","state":"CA"}`,
	})
	require.NoError(t, err)
	require.Equal(t, 400, result.StatusCode)
}

func TestAPIPassesCapabilityToken(t *testing.T) {
	backend := &fakeBackend{lease: Lease{
		LeaseID: "lease-1",
		Status:  StatusSucceeded,
		Result:  &Analysis{Summary: "Plain English", OverallRisk: "LOW"},
	}}
	api := NewAPI(backend, slog.Default())
	result, err := api.Handle(context.Background(), events.APIGatewayV2HTTPRequest{
		RouteKey:       "GET /leases/{leaseId}",
		PathParameters: map[string]string{"leaseId": "lease-1"},
		Headers:        map[string]string{"x-lease-token": "secret"},
	})
	require.NoError(t, err)
	require.Equal(t, 200, result.StatusCode)
	require.Equal(t, "secret", backend.token)
	require.Contains(t, result.Body, `"result":{"summary":"Plain English"`)
	require.NotContains(t, result.Body, "ResultJSON")
}

func TestAPIMasksInternalErrors(t *testing.T) {
	backend := &fakeBackend{err: errors.New("database details")}
	api := NewAPI(backend, slog.New(slog.NewTextHandler(io.Discard, nil)))
	result, err := api.Handle(context.Background(), events.APIGatewayV2HTTPRequest{
		RouteKey:       "GET /leases/{leaseId}",
		PathParameters: map[string]string{"leaseId": "missing"},
		Headers:        map[string]string{"x-lease-token": "secret"},
	})
	require.NoError(t, err)
	require.Equal(t, 500, result.StatusCode)
	require.NotContains(t, result.Body, "database")
}

func TestParseAnalysisHandlesFencedJSON(t *testing.T) {
	result, err := parseAnalysis("```json\n{\"summary\":\"Clear lease\",\"overallRisk\":\"LOW\"}\n```")
	require.NoError(t, err)
	require.Equal(t, "Clear lease", result.Summary)
}
