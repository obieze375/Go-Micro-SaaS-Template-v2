import assert from "node:assert/strict";
import test from "node:test";
import { createHandler } from "./index.mjs";

test("worker records successful task completion", async () => {
  const calls = [];
  const handler = createHandler({
    dynamodbClient: {
      send: async (command) => calls.push(command.input),
    },
    now: () => new Date("2026-01-01T00:00:00.000Z"),
    mainTableName: "tasks",
    resultTtlDays: "7",
  });

  await handler({
    Records: [
      {
        messageId: "message-1",
        body: JSON.stringify({
          taskId: "task-1",
          requestedBy: "test",
          input: { value: 42 },
        }),
      },
    ],
  });

  assert.equal(calls.length, 1);
  assert.equal(calls[0].TableName, "tasks");
  assert.equal(calls[0].ExpressionAttributeValues[":status"].S, "SUCCEEDED");
  const result = JSON.parse(calls[0].ExpressionAttributeValues[":result"].S);
  assert.equal(result.taskId, "task-1");
  assert.deepEqual(result.input, { value: 42 });
});

test("worker ignores malformed and incomplete queue records", async () => {
  const client = { send: () => assert.fail("AWS must not be called") };
  const handler = createHandler({
    dynamodbClient: client,
    mainTableName: "tasks",
  });
  await handler({ Records: [{ body: "not-json" }, { body: "{}" }] });
});

test("worker records FAILED and rethrows when completion update fails", async () => {
  const calls = [];
  const handler = createHandler({
    dynamodbClient: {
      send: async (command) => {
        calls.push(command.input);
        if (calls.length === 1) {
          throw new Error("write unavailable");
        }
      },
    },
    mainTableName: "tasks",
    now: () => new Date("2026-01-01T00:00:00.000Z"),
  });

  await assert.rejects(
    handler({
      Records: [{ body: JSON.stringify({ taskId: "task-2" }) }],
    }),
    /write unavailable/,
  );
  assert.equal(calls.length, 2);
  assert.equal(calls[1].ExpressionAttributeValues[":status"].S, "FAILED");
  assert.match(
    calls[1].ExpressionAttributeValues[":result"].S,
    /write unavailable/,
  );
});
