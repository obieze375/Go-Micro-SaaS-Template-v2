package main

import (
	"context"
	"log"
	"log/slog"
	"os"
	"strconv"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/inokone/go-micro-saas/internal/leaselens"
)

func main() {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		log.Fatalf("load AWS configuration: %v", err)
	}
	deleteSources, err := strconv.ParseBool(env("DELETE_SOURCE_AFTER_ANALYSIS", "true"))
	if err != nil {
		log.Fatal("DELETE_SOURCE_AFTER_ANALYSIS must be true or false")
	}
	worker := leaselens.NewWorker(
		required("MAIN_TABLE_NAME"),
		required("APP_DATA_BUCKET"),
		env("BEDROCK_MODEL_ID", "amazon.nova-lite-v1:0"),
		deleteSources,
		dynamodb.NewFromConfig(cfg),
		s3.NewFromConfig(cfg),
		bedrockruntime.NewFromConfig(cfg),
		slog.Default(),
	)
	lambda.Start(worker.Handle)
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
