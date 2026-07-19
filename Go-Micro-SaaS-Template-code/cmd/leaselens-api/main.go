package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"strconv"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/inokone/go-micro-saas/internal/leaselens"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("load AWS configuration: %v", err)
	}
	retentionDays, err := strconv.Atoi(env("LEASE_RETENTION_DAYS", "1"))
	if err != nil || retentionDays < 1 {
		log.Fatal("LEASE_RETENTION_DAYS must be a positive integer")
	}
	backend := leaselens.NewAWSBackend(
		required("MAIN_TABLE_NAME"),
		required("TASK_QUEUE_URL"),
		required("APP_DATA_BUCKET"),
		retentionDays,
		dynamodb.NewFromConfig(cfg),
		s3.NewFromConfig(cfg),
		sqs.NewFromConfig(cfg),
	)
	api := leaselens.NewAPI(backend, slog.Default())
	lambda.Start(api.Handle)
}

func required(name string) string {
	value := os.Getenv(name)
	if value == "" {
		log.Fatalf("%s is required", name)
	}
	return value
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
