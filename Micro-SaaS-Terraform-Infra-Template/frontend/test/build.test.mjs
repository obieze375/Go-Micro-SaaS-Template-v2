import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import { build, normalizeApiEndpoint } from "../scripts/build.mjs";

test("normalizes an API endpoint and rejects unsafe protocols", () => {
  assert.equal(
    normalizeApiEndpoint("https://api.example.test/"),
    "https://api.example.test",
  );
  assert.throws(() => normalizeApiEndpoint("file:///tmp/api"), /http or https/);
  assert.throws(() => normalizeApiEndpoint(""), /required/);
});

test("build injects the API endpoint and copies static assets", async () => {
  await build("https://api.example.test/");
  const root = path.resolve(
    path.dirname(fileURLToPath(import.meta.url)),
    "..",
    "dist",
  );
  const config = await readFile(path.join(root, "config.js"), "utf8");
  const html = await readFile(path.join(root, "index.html"), "utf8");
  assert.match(config, /"https:\/\/api\.example\.test"/);
  assert.doesNotMatch(config, /__API_ENDPOINT__/);
  assert.match(html, /Understand your lease/);
  assert.match(html, /deleted after analysis/);
});
