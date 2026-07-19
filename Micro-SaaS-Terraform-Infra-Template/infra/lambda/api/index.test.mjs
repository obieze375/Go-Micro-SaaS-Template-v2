import assert from "node:assert/strict";
import test from "node:test";
import { createHandler } from "./index.mjs";

const event = (routeKey, method, extra = {}) => ({
  requestContext: { routeKey, http: { method } },
  headers: { origin: "https://app.example.test" },
  ...extra,
});

test("health is available without calling AWS", async () => {
  const failClient = { send: () => assert.fail("AWS must not be called") };
  const handler = createHandler({
    dynamodbClient: failClient,
    sqsClient: failClient,
    now: () => new Date("2026-01-01T00:00:00.000Z"),
    mainTableName: "table",
    taskQueueUrl: "queue",
  });

  const result = await handler(event("GET /health", "GET"));
  assert.equal(result.statusCode, 200);
  assert.deepEqual(JSON.parse(result.body), {
    ok: true,
    service: "serverless-base-api",
    timestamp: "2026-01-01T00:00:00.000Z",
  });
  assert.equal(
    result.headers["access-control-allow-origin"],
    "https://app.example.test",
  );
});

test("task creation persists before queueing and returns its id", async () => {
  const calls = [];
  const handler = createHandler({
    dynamodbClient: {
      send: async (command) => calls.push(["dynamodb", command.input]),
    },
    sqsClient: { send: async (command) => calls.push(["sqs", command.input]) },
    randomUUID: () => "fixed-task-id",
    now: () => new Date("2026-01-01T00:00:00.000Z"),
    mainTableName: "table",
    taskQueueUrl: "queue",
  });

  const result = await handler(
    event("POST /tasks", "POST", { body: JSON.stringify({ value: 42 }) }),
  );

  assert.equal(result.statusCode, 202);
  assert.deepEqual(JSON.parse(result.body), {
    taskId: "fixed-task-id",
    status: "QUEUED",
  });
  assert.equal(calls[0][0], "dynamodb");
  assert.equal(calls[0][1].Item.status.S, "QUEUED");
  assert.equal(calls[1][0], "sqs");
  assert.deepEqual(JSON.parse(calls[1][1].MessageBody).input, { value: 42 });
});

test("invalid JSON is rejected without AWS calls", async () => {
  const failClient = { send: () => assert.fail("AWS must not be called") };
  const handler = createHandler({
    dynamodbClient: failClient,
    sqsClient: failClient,
    mainTableName: "table",
    taskQueueUrl: "queue",
  });
  const result = await handler(
    event("POST /tasks", "POST", { body: "{not-json" }),
  );
  assert.equal(result.statusCode, 400);
});

test("task lookup maps DynamoDB attributes", async () => {
  const handler = createHandler({
    dynamodbClient: {
      send: async () => ({
        Item: {
          taskId: { S: "abc" },
          status: { S: "SUCCEEDED" },
          payload: { S: '{"value":42}' },
          result: { S: '{"answer":84}' },
        },
      }),
    },
    mainTableName: "table",
  });
  const result = await handler(
    event("GET /tasks/{taskId}", "GET", {
      pathParameters: { taskId: "abc" },
    }),
  );
  assert.equal(result.statusCode, 200);
  assert.deepEqual(JSON.parse(result.body).task.result, { answer: 84 });
});
