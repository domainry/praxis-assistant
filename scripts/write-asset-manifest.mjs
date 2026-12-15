#!/usr/bin/env node
import { createHash } from "node:crypto"
import { readdirSync, readFileSync, statSync, writeFileSync } from "node:fs"
import { join, relative, resolve, sep } from "node:path"

const root = resolve(process.argv[2] ?? "")
if (!root || !statSync(root).isDirectory()) throw new Error("frontend staging directory is required")

function filesBelow(directory) {
  return readdirSync(directory).flatMap((name) => {
    const path = join(directory, name)
    return statSync(path).isDirectory() ? filesBelow(path) : [path]
  })
}

const files = filesBelow(root)
  .filter((path) => relative(root, path) !== "asset-manifest.json")
  .map((path) => {
    const content = readFileSync(path)
    return {
      path: relative(root, path).split(sep).join("/"),
      bytes: content.length,
      sha256: createHash("sha256").update(content).digest("hex"),
    }
  })
  .sort((left, right) => left.path.localeCompare(right.path))

writeFileSync(join(root, "asset-manifest.json"), JSON.stringify({ schema_version: "1", files }, null, 2) + "\n")
