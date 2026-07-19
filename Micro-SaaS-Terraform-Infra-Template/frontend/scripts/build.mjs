import { cp, mkdir, readFile, rm, writeFile } from "node:fs/promises";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const source = path.join(root, "src");
const destination = path.join(root, "dist");

export function normalizeApiEndpoint(value) {
  if (!value) {
    throw new Error("API_ENDPOINT is required");
  }
  const url = new URL(value);
  if (!["http:", "https:"].includes(url.protocol)) {
    throw new Error("API_ENDPOINT must use http or https");
  }
  return url.toString().replace(/\/$/, "");
}

export async function build(apiEndpoint = process.env.API_ENDPOINT) {
  const endpoint = normalizeApiEndpoint(apiEndpoint);
  await rm(destination, { recursive: true, force: true });
  await mkdir(destination, { recursive: true });
  await cp(source, destination, { recursive: true });

  const templatePath = path.join(destination, "config.js");
  const template = await readFile(templatePath, "utf8");
  await writeFile(
    templatePath,
    template.replace("__API_ENDPOINT__", JSON.stringify(endpoint)),
    "utf8",
  );
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  await build();
}
