#!/usr/bin/env node
import process from "node:process";

const endpoint = (process.env.API_ENDPOINT || process.argv[2] || "").replace(
  /\/$/,
  "",
);
const authEnabled = process.env.AUTH_ENABLED === "true";
const timeoutMs = Number(process.env.SMOKE_TIMEOUT_MS || 120000);
const requestTimeoutMs = Number(process.env.REQUEST_TIMEOUT_MS || 10000);
const startedAt = Date.now();

if (!endpoint) {
  console.error("API_ENDPOINT or the first positional argument is required");
  process.exit(2);
}

const sleep = (milliseconds) =>
  new Promise((resolve) => setTimeout(resolve, milliseconds));

async function request(path, options = {}) {
  const response = await fetch(`${endpoint}${path}`, {
    ...options,
    signal: AbortSignal.timeout(requestTimeoutMs),
  });
  let body;
  try {
    body = await response.json();
  } catch {
    body = {};
  }
  if (!response.ok) {
    throw new Error(
      `${options.method || "GET"} ${path}: HTTP ${response.status}`,
    );
  }
  return body;
}

async function retry(label, operation) {
  let lastError;
  while (Date.now() - startedAt < timeoutMs) {
    try {
      return await operation();
    } catch (error) {
      lastError = error;
      console.log(`${label} not ready: ${error.message}`);
      await sleep(3000);
    }
  }
  throw new Error(
    `${label} timed out: ${lastError?.message || "unknown error"}`,
  );
}

try {
  await retry("health check", async () => {
    const health = await request("/health");
    if (health.ok !== true) {
      throw new Error("health response did not contain ok=true");
    }
    return health;
  });
  console.log("Health check passed");

  if (authEnabled) {
    console.log("AUTH_ENABLED=true; authenticated lease lifecycle is skipped");
    process.exit(0);
  }

  const created = await retry("lease upload creation", () =>
    request("/leases/uploads", {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({
        filename: "smoke-test.txt",
        contentType: "text/plain",
        state: "CA",
      }),
    }),
  );
  if (!created.leaseId || !created.accessToken || !created.uploadUrl) {
    throw new Error("lease upload response was incomplete");
  }

  const lease = await request(`/leases/${encodeURIComponent(created.leaseId)}`, {
    headers: { "x-lease-token": created.accessToken },
  });
  if (lease.status !== "AWAITING_UPLOAD") {
    throw new Error(`unexpected lease status ${lease.status}`);
  }
  await request(`/leases/${encodeURIComponent(created.leaseId)}`, {
    method: "DELETE",
    headers: { "x-lease-token": created.accessToken },
  });
  console.log(`Lease API lifecycle passed for ${created.leaseId}`);
} catch (error) {
  console.error(`Smoke test failed: ${error.message}`);
  process.exit(1);
}
