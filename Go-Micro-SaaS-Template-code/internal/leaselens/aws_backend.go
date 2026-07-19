package leaselens

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

const maxDocumentBytes = 4_500_000

type AWSBackend struct {
	tableName     string
	queueURL      string
	bucket        string
	retentionDays int
	dynamo        *dynamodb.Client
	s3            *s3.Client
	presign       *s3.PresignClient
	sqs           *sqs.Client
	now           func() time.Time
}

func NewAWSBackend(tableName, queueURL, bucket string, retentionDays int, dynamo *dynamodb.Client, s3Client *s3.Client, sqsClient *sqs.Client) *AWSBackend {
	return &AWSBackend{
		tableName: tableName, queueURL: queueURL, bucket: bucket, retentionDays: retentionDays,
		dynamo: dynamo, s3: s3Client, presign: s3.NewPresignClient(s3Client), sqs: sqsClient, now: time.Now,
	}
}

func (b *AWSBackend) CreateUpload(ctx context.Context, input UploadRequest) (Upload, error) {
	id, err := randomToken(18)
	if err != nil {
		return Upload{}, err
	}
	accessToken, err := randomToken(32)
	if err != nil {
		return Upload{}, err
	}
	extension := strings.ToLower(filepath.Ext(input.Filename))
	if extension != ".pdf" && extension != ".txt" {
		extension = map[string]string{"application/pdf": ".pdf", "text/plain": ".txt"}[input.ContentType]
	}
	objectKey := fmt.Sprintf("leases/%s/source%s", id, extension)
	lease := NewLease(id, input.Filename, input.ContentType, input.State, objectKey, hashToken(accessToken), b.now(), b.retentionDays)
	item, err := attributevalue.MarshalMap(lease)
	if err != nil {
		return Upload{}, err
	}
	if _, err = b.dynamo.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(b.tableName),
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(pk)"),
	}); err != nil {
		return Upload{}, fmt.Errorf("create lease: %w", err)
	}
	signed, err := b.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(b.bucket),
		Key:         aws.String(objectKey),
		ContentType: aws.String(input.ContentType),
	}, s3.WithPresignExpires(10*time.Minute))
	if err != nil {
		return Upload{}, fmt.Errorf("sign upload: %w", err)
	}
	return Upload{LeaseID: id, AccessToken: accessToken, UploadURL: signed.URL, ExpiresIn: 600}, nil
}

func (b *AWSBackend) QueueAnalysis(ctx context.Context, leaseID, accessToken string) (Lease, error) {
	lease, err := b.authorizedLease(ctx, leaseID, accessToken)
	if err != nil {
		return Lease{}, err
	}
	if lease.Status == StatusSucceeded || lease.Status == StatusProcessing || lease.Status == StatusQueued {
		return lease, nil
	}
	head, err := b.s3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(b.bucket), Key: aws.String(lease.ObjectKey)})
	if err != nil {
		return Lease{}, fmt.Errorf("%w: upload the document before requesting analysis", ErrInvalidInput)
	}
	if head.ContentLength == nil || *head.ContentLength <= 0 || *head.ContentLength > maxDocumentBytes {
		return Lease{}, fmt.Errorf("%w: document must be smaller than 4.5 MB", ErrInvalidInput)
	}
	now := b.now().UTC().Format(time.RFC3339)
	_, err = b.dynamo.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                aws.String(b.tableName),
		Key:                      leaseKey(leaseID),
		UpdateExpression:         aws.String("SET #status = :status, updatedAt = :updated REMOVE #error"),
		ConditionExpression:      aws.String("attribute_exists(pk) AND (#status = :awaiting OR #status = :failed)"),
		ExpressionAttributeNames: map[string]string{"#status": "status", "#error": "error"},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":status":   &types.AttributeValueMemberS{Value: StatusQueued},
			":updated":  &types.AttributeValueMemberS{Value: now},
			":awaiting": &types.AttributeValueMemberS{Value: StatusAwaitingUpload},
			":failed":   &types.AttributeValueMemberS{Value: StatusFailed},
		},
	})
	if err != nil {
		return Lease{}, fmt.Errorf("mark lease queued: %w", err)
	}
	message, _ := json.Marshal(map[string]string{"leaseId": leaseID})
	if _, err = b.sqs.SendMessage(ctx, &sqs.SendMessageInput{QueueUrl: aws.String(b.queueURL), MessageBody: aws.String(string(message))}); err != nil {
		return Lease{}, fmt.Errorf("queue analysis: %w", err)
	}
	lease.Status = StatusQueued
	lease.UpdatedAt = now
	return lease, nil
}

func (b *AWSBackend) GetLease(ctx context.Context, leaseID, accessToken string) (Lease, error) {
	return b.authorizedLease(ctx, leaseID, accessToken)
}

func (b *AWSBackend) DeleteLease(ctx context.Context, leaseID, accessToken string) error {
	lease, err := b.authorizedLease(ctx, leaseID, accessToken)
	if err != nil {
		return err
	}
	if _, err = b.s3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(b.bucket), Key: aws.String(lease.ObjectKey)}); err != nil {
		return fmt.Errorf("delete source lease: %w", err)
	}
	_, err = b.dynamo.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: aws.String(b.tableName), Key: leaseKey(leaseID)})
	return err
}

func (b *AWSBackend) authorizedLease(ctx context.Context, leaseID, accessToken string) (Lease, error) {
	if leaseID == "" || accessToken == "" {
		return Lease{}, ErrUnauthorized
	}
	output, err := b.dynamo.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(b.tableName),
		Key:            leaseKey(leaseID),
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return Lease{}, err
	}
	if len(output.Item) == 0 {
		return Lease{}, ErrNotFound
	}
	var lease Lease
	if err := attributevalue.UnmarshalMap(output.Item, &lease); err != nil {
		return Lease{}, err
	}
	expected, decodeErr := hex.DecodeString(lease.TokenHash)
	actualHash := sha256.Sum256([]byte(accessToken))
	if decodeErr != nil || len(expected) != len(actualHash) || subtle.ConstantTimeCompare(expected, actualHash[:]) != 1 {
		return Lease{}, ErrUnauthorized
	}
	if lease.ResultJSON != "" {
		var analysis Analysis
		if err := json.Unmarshal([]byte(lease.ResultJSON), &analysis); err != nil {
			return Lease{}, fmt.Errorf("decode lease analysis: %w", err)
		}
		lease.Result = &analysis
	}
	return lease, nil
}

func leaseKey(id string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{
		"pk": &types.AttributeValueMemberS{Value: "LEASE#" + id},
		"sk": &types.AttributeValueMemberS{Value: "METADATA"},
	}
}

func randomToken(bytes int) (string, error) {
	value := make([]byte, bytes)
	if _, err := rand.Read(value); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value), nil
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
