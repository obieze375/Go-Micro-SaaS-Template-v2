import { DynamoDBClient, UpdateItemCommand } from "@aws-sdk/client-dynamodb";

const ddb = new DynamoDBClient({});

const {
  MAIN_TABLE_NAME = "",
  TABLE_PARTITION_KEY = "pk",
  TABLE_SORT_KEY = "sk",
  WORKER_RESULT_TTL_DAYS = "14",
} = process.env;

function toStringAttr(value) {
  return { S: String(value) };
}

function toNumberAttr(value) {
  return { N: String(value) };
}

async function markFailed(client, tableName, taskId, now, reason) {
  if (!tableName || !taskId) {
    return;
  }
  await client.send(
    new UpdateItemCommand({
      TableName: tableName,
      Key: {
        [TABLE_PARTITION_KEY]: toStringAttr(`TASK#${taskId}`),
        [TABLE_SORT_KEY]: toStringAttr(`TASK#${taskId}`),
      },
      UpdateExpression:
        "SET #status = :status, #updatedAt = :updatedAt, #result = :result",
      ExpressionAttributeNames: {
        "#status": "status",
        "#updatedAt": "updatedAt",
        "#result": "result",
      },
      ExpressionAttributeValues: {
        ":status": toStringAttr("FAILED"),
        ":updatedAt": toStringAttr(now),
        ":result": toStringAttr(JSON.stringify({ error: reason })),
      },
    }),
  );
}

export function createHandler({
  dynamodbClient = ddb,
  now = () => new Date(),
  mainTableName = MAIN_TABLE_NAME,
  resultTtlDays = WORKER_RESULT_TTL_DAYS,
} = {}) {
  return async function workerHandler(event) {
    const records = event.Records || [];
    const ttlDays = Number.parseInt(resultTtlDays, 10);

    for (const record of records) {
      let payload = {};
      try {
        payload = JSON.parse(record.body || "{}");
      } catch {
        payload = {};
      }

      const {
        taskId,
        requestedBy = "system",
        input = {},
        metadata = {},
      } = payload;

      if (!taskId || !mainTableName) {
        continue;
      }

      const timestamp = now().toISOString();
      const summary = {
        message: "Base worker processed queued task.",
        taskId,
        processedAt: timestamp,
        requestedBy,
        input,
        metadata,
        queueMessageId: record.messageId || null,
      };

      try {
        await dynamodbClient.send(
          new UpdateItemCommand({
            TableName: mainTableName,
            Key: {
              [TABLE_PARTITION_KEY]: toStringAttr(`TASK#${taskId}`),
              [TABLE_SORT_KEY]: toStringAttr(`TASK#${taskId}`),
            },
            UpdateExpression:
              "SET #status = :status, #updatedAt = :updatedAt, #result = :result, #completedAt = :completedAt, #ttl = :ttl",
            ExpressionAttributeNames: {
              "#status": "status",
              "#updatedAt": "updatedAt",
              "#result": "result",
              "#completedAt": "completedAt",
              "#ttl": "expiresAt",
            },
            ExpressionAttributeValues: {
              ":status": toStringAttr("SUCCEEDED"),
              ":updatedAt": toStringAttr(timestamp),
              ":result": toStringAttr(JSON.stringify(summary)),
              ":completedAt": toStringAttr(timestamp),
              ":ttl": toNumberAttr(
                Math.floor(Date.now() / 1000) + ttlDays * 24 * 60 * 60,
              ),
            },
          }),
        );
      } catch (error) {
        await markFailed(
          dynamodbClient,
          mainTableName,
          taskId,
          timestamp,
          error?.message || "Worker update failed",
        );
        throw error;
      }
    }
  };
}

export const handler = createHandler();
