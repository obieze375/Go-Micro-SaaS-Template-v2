# LeaseLens

LeaseLens is a privacy-first lease analyzer built from the Go Micro SaaS and
Micro SaaS Terraform templates in this repository. A renter uploads a PDF or
plain-text lease, receives a structured plain-English review, and can delete
the result.

## MVP capabilities

- Red flags, unusual clauses, fees, deposits, and penalties
- Cautious state-specific renter-rights guidance
- Negotiation points with suggested replacement language
- Move-out checklist
- Direct browser-to-S3 uploads with unguessable capability tokens
- Source document deletion after successful analysis and a one-day S3
  lifecycle backstop, including non-current versions
- One-day DynamoDB result retention by default

LeaseLens is an educational tool, not legal advice. The MVP deliberately does
not provide neighborhood rent comparisons: that claim requires a licensed,
current rental-data source and should not be inferred by an LLM.

## Architecture

The application uses two Go 1.24 AWS Lambda entrypoints in
`Go-Micro-SaaS-Template-code/cmd`:

1. `leaselens-api` creates presigned uploads, queues analysis, returns results,
   and deletes leases.
2. `leaselens-worker` reads the private S3 object, calls the Bedrock Converse
   API, validates structured JSON, stores the result in DynamoDB, and deletes
   the source.

The Terraform stack provisions API Gateway, Lambda, S3, SQS with a dead-letter
queue, DynamoDB, CloudFront, and the static frontend. No lease content is sent
to a third-party API outside the configured AWS account and Bedrock service.

## Local verification

```bash
cd Go-Micro-SaaS-Template-code
go test ./...

cd ../Micro-SaaS-Terraform-Infra-Template/frontend
npm ci
API_ENDPOINT=https://api.example.test npm test
API_ENDPOINT=https://api.example.test npm run build
```

Terraform expects Linux ARM64 `bootstrap` binaries before planning:

```bash
cd Go-Micro-SaaS-Template-code
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags lambda.norpc \
  -o ../Micro-SaaS-Terraform-Infra-Template/infra/lambda/api/bootstrap \
  ./cmd/leaselens-api
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags lambda.norpc \
  -o ../Micro-SaaS-Terraform-Infra-Template/infra/lambda/worker/bootstrap \
  ./cmd/leaselens-worker
```

## AWS deployment

The GitHub Actions workflow validates every pull request and deploys on `main`
or manual dispatch. Before deployment:

1. Bootstrap each state bucket from
   `Micro-SaaS-Terraform-Infra-Template/infra/bootstrap`.
2. Configure GitHub OIDC roles and repository variables documented in the
   infrastructure README.
3. Enable model access for `amazon.nova-lite-v1:0` in the target AWS region,
   or set `bedrock_model_id` to another Bedrock Converse model that accepts
   PDF and text document blocks.
4. Narrow `bedrock_model_resource_arns` and both CORS origin lists for
   production.
5. Merge to `main` or manually run **Serverless CI/CD**.

The deployment outputs the CloudFront frontend URL and API endpoint. Payment,
subscriptions, account dashboards, attorney escalation, and licensed market
rent data remain post-MVP integrations.
