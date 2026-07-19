# Micro-SaaS serverless Terraform template

Production-oriented AWS infrastructure and CI/CD for two Node.js 20 Lambda
functions, API Gateway, SQS, DynamoDB, a private S3-hosted static frontend, and
CloudFront. The project does not contain or build Go.

![Infrastructure overview](infra.png)

## Prerequisites

- Terraform 1.10+ (native S3 `use_lockfile` state locking is used)
- Node.js 20, npm, AWS CLI v2, and an AWS account
- Local AWS credentials for manual deployment, or GitHub OIDC roles for CI/CD

## One-time remote-state bootstrap

The backend bucket must exist before the application root can initialize. The
small bootstrap root intentionally begins with local state:

```bash
terraform -chdir=infra/bootstrap init
terraform -chdir=infra/bootstrap apply \
  -var='aws_region=us-east-1' \
  -var='state_bucket_name=globally-unique-micro-saas-tf-state'
```

Store the bootstrap state securely. The bucket has versioning, SSE-S3
encryption, bucket-owner-enforced ownership, all public access blocked, and
`force_destroy = false`. A `prevent_destroy` lifecycle guard requires an
explicit code change before bucket deletion. Do not run bootstrap concurrently.

Backend examples are in `infra/terraform/environments/*.backend.hcl.example`.
Development and production use distinct keys. Copy one to an ignored
`.backend.hcl` file and replace the bucket:

```bash
cp infra/terraform/environments/development.backend.hcl.example \
  infra/terraform/environments/development.backend.hcl
terraform -chdir=infra/terraform init \
  -backend-config=environments/development.backend.hcl
```

S3 lockfiles protect concurrent state operations; no DynamoDB lock table is
required.

## Local build, test, plan, and deploy

```bash
npm ci --prefix infra/lambda/api
npm test --prefix infra/lambda/api
npm ci --prefix infra/lambda/worker
npm test --prefix infra/lambda/worker
npm ci --prefix frontend
API_ENDPOINT=https://api.example.test npm run check --prefix frontend

terraform fmt -check -recursive
terraform -chdir=infra/terraform init -backend=false
terraform -chdir=infra/terraform validate
terraform -chdir=infra/terraform init -reconfigure \
  -backend-config=environments/development.backend.hcl
terraform -chdir=infra/terraform plan \
  -var-file=environments/development.tfvars.example
```

After applying, publish the frontend with the Terraform-generated endpoint:

```bash
terraform -chdir=infra/terraform apply
API_ENDPOINT="$(terraform -chdir=infra/terraform output -raw api_endpoint)" \
  npm run build --prefix frontend
aws s3 sync frontend/dist \
  "s3://$(terraform -chdir=infra/terraform output -raw frontend_bucket_name)" \
  --delete
aws cloudfront create-invalidation \
  --distribution-id "$(terraform -chdir=infra/terraform output -raw cloudfront_distribution_id)" \
  --paths '/*'
```

The committed tfvars examples are safe templates, not credentials. Copy them to
ignored files for customization. Both keep bucket `force_destroy` false;
production also defaults to longer log retention. Replace example CORS origins.
Enabling Cognito protects task routes; `/health` remains public.

## GitHub Actions setup

The repository-root workflow is `.github/workflows/serverless-cicd.yml`.
GitHub only discovers workflows at the repository root, even though this
serverless application is in a nested directory. The workflow uses OIDC and
never reads static AWS access keys. Create these
repository-level variables under **Settings → Secrets and variables → Actions
→ Variables**:

| Variable                          | Purpose                                            |
| --------------------------------- | -------------------------------------------------- |
| `AWS_REGION`                      | Deployment/backend region; defaults to `us-east-1` |
| `TF_STATE_BUCKET_DEVELOPMENT`     | Bootstrapped development state bucket              |
| `TF_STATE_BUCKET_PRODUCTION`      | Bootstrapped production state bucket               |
| `AWS_PLAN_ROLE_ARN_DEVELOPMENT`   | PR plan role for development                       |
| `AWS_PLAN_ROLE_ARN_PRODUCTION`    | PR plan role for production                        |
| `AWS_DEPLOY_ROLE_ARN_DEVELOPMENT` | Development apply/deploy role                      |
| `AWS_DEPLOY_ROLE_ARN_PRODUCTION`  | Production apply/deploy role                       |

No GitHub secrets are required. These variables are identifiers, not
credentials. Environment-level variables may override repository variables for
deploy jobs, but PR plan jobs need plan-role and state variables at repository
scope.

Create GitHub environments named `development` and `production` under
**Settings → Environments**. Merely naming `environment: production` in YAML
does not configure protection. Manually configure production required
reviewers, prevent self-review if appropriate, and restrict deployment branches
to `main`. Add equivalent development controls if desired. The production job
waits for configured approval before OIDC credentials are requested.

### OIDC trust and AWS permissions

Add GitHub's OIDC provider (`token.actions.githubusercontent.com`) in each AWS
account. Role trust must require audience `sts.amazonaws.com`, pin the
`token.actions.githubusercontent.com:sub` claim, and never trust an arbitrary
repository. Typical subjects are:

- plan roles: `repo:OWNER/REPOSITORY:pull_request`
- development deploy:
  `repo:OWNER/REPOSITORY:environment:development`
- production deploy:
  `repo:OWNER/REPOSITORY:environment:production`

Use separate trust statements if needed. The privileged plan job explicitly
skips fork pull requests because running untrusted PR code with any AWS role is
unsafe. Their unprivileged build, unit-test, formatting, and validation jobs
still run; create a trusted-branch PR after reviewing a fork when an AWS-backed
plan is required.

Plan roles need read/list/describe access for modeled resources plus backend
access to read state and create/delete the S3 `.tflock` object. Deploy roles
need backend object/version access and create/update/delete/tag permissions for
IAM, Lambda, API Gateway v2, CloudWatch Logs, DynamoDB, SQS, S3, CloudFront,
Cognito, Route 53, ACM, and SES where enabled. They need `iam:PassRole` limited
to Lambda execution roles. Frontend publication needs `s3:ListBucket`,
`s3:GetObject`, `s3:PutObject`, and `s3:DeleteObject` on its bucket, plus
`cloudfront:CreateInvalidation` and `cloudfront:GetInvalidation`. Scope
resources, regions, role paths, and tag conditions to this project. Use AWS
Access Analyzer and CloudTrail to tighten the initial policy.

## Pipeline behavior

- Every pull request runs `npm ci`, tests both Lambda packages without live AWS
  calls, tests/builds the dependency-free frontend, checks Terraform formatting,
  and validates both Terraform roots.
- Trusted PRs plan development and production through separate OIDC plan roles.
  Plans skip cleanly during initial setup until all plan-role and state-bucket
  variables listed above exist. Readable plan output, logs, and frontend output
  are retained 14 days.
- A push/merge to `main` deploys production. Manual workflow dispatch deploys
  development or production. Production always uses the literal GitHub
  `production` environment.
- Deployment installs production Lambda dependencies, creates and applies a
  fresh saved plan, builds with Terraform's `api_endpoint`, syncs S3, waits for
  CloudFront invalidation, and runs smoke tests.
- Deployment evidence is retained 30 days. Environment concurrency prevents
  overlapping applies; only superseded PR runs are cancelled.

The smoke test retries `/health`, then—when auth is disabled—creates a task and
polls until the worker reports `SUCCEEDED`. It has bounded request/overall
timeouts and exits nonzero on failure:

```bash
API_ENDPOINT=https://example.execute-api.us-east-1.amazonaws.com \
  node scripts/smoke-test.mjs
```

With authentication enabled, set `AUTH_ENABLED=true`; health is tested and the
unauthenticated lifecycle is explicitly skipped.

## Operations, rollback, and monitoring

CloudWatch log groups cover API Gateway and both Lambdas. Monitor API 5xx and
latency, Lambda errors/throttles/duration, SQS age/depth and DLQ depth,
DynamoDB throttles, and CloudFront 4xx/5xx. Configure CloudWatch alarms and
notification destinations to match your policy; this template does not invent
alert recipients.

To roll back application code, revert the commit and run production deployment.
S3 versioning can recover an object, but normal frontend rollback should rebuild
and sync the known-good commit, then invalidate CloudFront. For state recovery,
stop applies, inspect S3 versions, back up the current object, and restore only
with peer review. Never delete a lock unless its Terraform process is confirmed
dead. Use `terraform plan -refresh-only` to investigate drift and import
intentional out-of-band resources before apply.

## Mobius / DevOps stage evidence

| Stage   | Automated validation                                                                                                         |
| ------- | ---------------------------------------------------------------------------------------------------------------------------- |
| Plan    | PR jobs generate development and production plans using remote state and OIDC.                                               |
| Code    | Pull requests trigger checks; branch protection can require them before merge.                                               |
| Build   | `npm ci` creates Lambda dependency trees and frontend build creates `dist` with the endpoint.                                |
| Test    | Built-in Node tests exercise API/worker logic with fake AWS clients; frontend tests verify injection.                        |
| Release | Commit SHA, readable plan output, build output, and logs are retained as artifacts; sensitive binary plans are not uploaded. |
| Deploy  | Environment-gated jobs apply Terraform, sync S3, and invalidate CloudFront without static keys.                              |
| Operate | Concurrency, state locking/versioning, bounded jobs, rollback guidance, and dispatch support operations.                     |
| Monitor | Post-deploy health/task lifecycle checks fail bad deployments; CloudWatch signals are documented.                            |
