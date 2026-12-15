#!/usr/bin/env node

import fs from "node:fs"
import path from "node:path"
import { spawnSync } from "node:child_process"

const args = process.argv.slice(2)
let projectArg = ""
let build = true
let runtime = false
let staticOnly = false
for (let index = 0; index < args.length; index += 1) {
  if (args[index] === "--project") projectArg = args[++index] ?? ""
  else if (args[index] === "--no-build") build = false
  else if (args[index] === "--runtime") runtime = true
  else if (args[index] === "--static-only") staticOnly = true
  else {
    console.error(`Unknown argument: ${args[index]}`)
    process.exit(2)
  }
}
if (!projectArg) {
  console.error("Usage: frontend-quality.mjs --project <frontend-dir> [--static-only] [--no-build] [--runtime]")
  process.exit(2)
}
if (staticOnly && runtime) {
  console.error("--static-only cannot be combined with --runtime")
  process.exit(2)
}

const project = path.resolve(projectArg)
const source = path.join(project, "src")
const packagePath = path.join(project, "package.json")
const designPath = path.join(project, "DESIGN.md")
const failures = []

function fail(code, file, detail) {
  failures.push({ code, file: path.relative(project, file) || ".", detail })
}

function collect(directory) {
  if (!fs.existsSync(directory)) return []
  return fs.readdirSync(directory, { withFileTypes: true }).flatMap((entry) => {
    if (["node_modules", "dist", "build", ".git", "vendor"].includes(entry.name)) return []
    const absolute = path.join(directory, entry.name)
    return entry.isDirectory() ? collect(absolute) : [absolute]
  })
}

const nativeControlTags = new Set([
  "button",
  "datalist",
  "details",
  "input",
  "optgroup",
  "option",
  "select",
  "summary",
  "textarea",
])

function quotedEnd(content, start) {
  const quote = content[start]
  let cursor = start + 1
  while (cursor < content.length) {
    if (content[cursor] === "\\") cursor = Math.min(content.length, cursor + 2)
    else if (content[cursor] === quote) return cursor + 1
    else cursor += 1
  }
  return cursor
}

function regexCanStart(content, start) {
  let cursor = start - 1
  while (cursor >= 0 && /\s/.test(content[cursor])) cursor -= 1
  return cursor < 0 || "([{=:,;!?&|+-*%^~>".includes(content[cursor])
}

function regexEnd(content, start) {
  let cursor = start + 1
  let inClass = false
  while (cursor < content.length) {
    if (content[cursor] === "\\") cursor = Math.min(content.length, cursor + 2)
    else if (content[cursor] === "[") {
      inClass = true
      cursor += 1
    } else if (content[cursor] === "]") {
      inClass = false
      cursor += 1
    } else if (content[cursor] === "/" && !inClass) {
      cursor += 1
      while (cursor < content.length && /[A-Za-z]/.test(content[cursor])) cursor += 1
      return cursor
    } else cursor += 1
  }
  return cursor
}

function nativeControlOffsets(content) {
  const offsets = []
  let cursor = 0
  while (cursor < content.length) {
    if (content[cursor] === "'" || content[cursor] === '"' || content[cursor] === "`") {
      const end = quotedEnd(content, cursor)
      if (content[cursor] === "`" && end > cursor + 1) {
        offsets.push(...nativeControlOffsets(content.slice(cursor + 1, end - 1)).map((offset) => offset + cursor + 1))
      }
      cursor = end
    } else if (content.startsWith("//", cursor)) {
      const end = content.indexOf("\n", cursor)
      cursor = end === -1 ? content.length : end + 1
    } else if (content.startsWith("/*", cursor)) {
      const end = content.indexOf("*/", cursor + 2)
      cursor = end === -1 ? content.length : end + 2
    } else if (content[cursor] === "/" && regexCanStart(content, cursor)) {
      cursor = regexEnd(content, cursor)
    } else if (content[cursor] === "<") {
      const start = cursor
      cursor += 1
      const nameStart = cursor
      while (cursor < content.length && /[A-Za-z0-9]/.test(content[cursor])) cursor += 1
      const name = content.slice(nameStart, cursor)
      const boundary = content[cursor]
      if (nativeControlTags.has(name) && (boundary === undefined || /\s|>|\//.test(boundary) || boundary === "$")) {
        offsets.push(start)
      }
    } else cursor += 1
  }
  return offsets
}

function isTestSource(relative) {
  return /(?:^|\/)(?:__tests__\/|[^/]+\.(?:test|spec)\.[cm]?[jt]sx?$)/.test(relative)
}

function allowsNativeControlImplementation(relative) {
  return relative.startsWith("components/ui/")
}

if (!fs.existsSync(packagePath)) fail("FRONTEND_PACKAGE_MISSING", packagePath, "package.json does not exist")
if (!fs.existsSync(source)) fail("FRONTEND_SOURCE_MISSING", source, "src directory does not exist")
if (!fs.existsSync(designPath)) fail("FRONTEND_DESIGN_CONTRACT_MISSING", designPath, "frontend/DESIGN.md does not exist")

const files = collect(source).filter((file) => /\.(?:[cm]?[jt]sx?|css|html)$/.test(file))
const htmlEntry = path.join(project, "index.html")
if (fs.existsSync(htmlEntry)) {
  const content = fs.readFileSync(htmlEntry, "utf8")
  for (const offset of nativeControlOffsets(content)) {
    const line = content.slice(0, offset).split("\n").length
    fail("NATIVE_CONTROL_FORBIDDEN", htmlEntry, `render interactive UI through shared themed controls instead of raw HTML at line ${line}`)
  }
}
const patterns = [
  ["FRONTEND_MOCK_CLIENT_FORBIDDEN", /\b(?:MockAppApi|RuntimeAppApi|MockProjectClient|mockApiClient)\b/g, "browser-owned Mock/Runtime client"],
  ["FRONTEND_INTERCEPTOR_FORBIDDEN", /\b(?:msw|MockServiceWorker|setupWorker|fetchMock|axios-mock-adapter)\b/g, "browser request interceptor"],
  ["FRONTEND_FETCH_OVERRIDE_FORBIDDEN", /(?:globalThis|window)\.fetch\s*=|spyOn\s*\(\s*(?:globalThis|window)\s*,\s*["']fetch["']/g, "fetch override"],
  ["FRONTEND_MODE_BRANCH_FORBIDDEN", /(?:VITE|REACT_APP|NEXT_PUBLIC)_[A-Z0-9_]*(?:MOCK|BACKEND_MODE)|\b(?:useMock|mockMode|backendMode)\b/g, "Mock/Runtime mode branch"],
  ["RETIRED_RUNTIME_SURFACE", /\/provision\b|\/domain-blueprints\b|\bdomainry-cli(?:-v2)?\b/g, "retired Builder/Provision surface"],
  ["DEAD_LINK", /(?:href|to)\s*=\s*["'](?:#|javascript:[^"']*)["']/gi, "placeholder link"],
  ["UNDEFINED_EVENT_HANDLER", /\b(?:onClick|onSubmit|onChange|onSelect|onPress|onCheckedChange|onValueChange)\s*=\s*\{\s*(?:undefined|null|false)\s*\}/g, "undefined event handler"],
  ["EMPTY_EVENT_HANDLER", /\b(?:onClick|onSubmit|onChange|onSelect|onPress|onCheckedChange|onValueChange)\s*=\s*\{\s*(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>\s*(?:\{\s*\}|(?:undefined|null|false|void\s+0))\s*\}/gs, "empty event handler"],
  ["CONSOLE_ONLY_EVENT_HANDLER", /\b(?:onClick|onSubmit|onChange|onSelect|onPress|onCheckedChange|onValueChange)\s*=\s*\{\s*(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>\s*\{\s*(?:console\.(?:log|debug|info|warn|error)\s*\([^;]*?\)\s*;?\s*)+\}\s*\}/gs, "console-only event handler"],
  ["ALERT_ONLY_EVENT_HANDLER", /\b(?:onClick|onSubmit|onChange|onSelect|onPress)\s*=\s*\{\s*(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*=>\s*\{?\s*(?:(?:window\.)?alert)\s*\([^;]*?\)\s*;?\s*\}?\s*\}/gs, "alert-only event handler"],
  ["TEXT_TOO_SMALL", /(?:text-\[(?:[0-9](?:\.\d+)?|1[01](?:\.\d+)?)px\]|font-size\s*:\s*(?:[0-9](?:\.\d+)?|1[01](?:\.\d+)?)px)/g, "font size below 12px"],
  ["FRONTEND_FOUNDATION_COPY_UNRESOLVED", /(?:这是可运行的登录与应用框架|产品基础已经可以运行|下一步根据已接受的需求替换本页|业务系统基础)/g, "bootstrap example copy must be replaced with product-specific content"],
]

for (const file of files) {
  const content = fs.readFileSync(file, "utf8")
  const relative = path.relative(source, file).replaceAll(path.sep, "/")
  const isTest = isTestSource(relative)
  for (const [code, pattern, detail] of patterns) {
    pattern.lastIndex = 0
    let match
    while ((match = pattern.exec(content))) {
      const line = content.slice(0, match.index).split("\n").length
      fail(code, file, `${detail} at line ${line}: ${match[0]}`)
      if (match[0].length === 0) pattern.lastIndex += 1
    }
  }
  if (!isTest && !allowsNativeControlImplementation(relative)) {
    for (const offset of nativeControlOffsets(content)) {
      const line = content.slice(0, offset).split("\n").length
      fail(
        "NATIVE_CONTROL_FORBIDDEN",
        file,
        `use a shared themed control instead of raw HTML at line ${line}: ${content.slice(offset, offset + 40).split(/[>\n]/, 1)[0]}`,
      )
    }
  }
  const isProjectClient = /^project-client\.(?:ts|tsx|js|jsx)$/.test(relative)
  if (!isProjectClient && !isTest) {
    const uploadRoute = /["'`]\/(?:api\/)?uploads(?:[/?"'`])/g
    let match
    while ((match = uploadRoute.exec(content))) {
      const line = content.slice(0, match.index).split("\n").length
      fail(
        "RUNTIME_UPLOAD_CLIENT_BYPASS",
        file,
        `Runtime upload route outside project-client.ts at line ${line}: ${match[0]}`,
      )
    }
  }
}

const projectClient = path.join(source, "project-client.ts")
const projectClientTSX = path.join(source, "project-client.tsx")
if (!fs.existsSync(projectClient) && !fs.existsSync(projectClientTSX)) {
  fail("PROJECT_CLIENT_MISSING", projectClient, "project-owned operations require one src/project-client.ts")
}

const clientCandidates = files.filter((file) => {
  const relative = path.relative(source, file).replaceAll(path.sep, "/")
  return /(?:^|\/)(?:project|app|business)-(?:api|client)\.(?:ts|tsx|js|jsx)$/.test(relative)
})
if (clientCandidates.length > 1) {
  fail("PROJECT_CLIENT_DUPLICATED", source, `found ${clientCandidates.map((item) => path.relative(source, item)).join(", ")}`)
}

let packageJson = null
if (fs.existsSync(packagePath)) {
  try {
    packageJson = JSON.parse(fs.readFileSync(packagePath, "utf8"))
  } catch (error) {
    fail("FRONTEND_PACKAGE_INVALID", packagePath, error instanceof Error ? error.message : String(error))
  }
}

if (runtime) {
  const runtimeFiles = [source, path.join(project, "tests"), path.join(project, "e2e"), path.join(project, "scripts")]
    .flatMap(collect)
    .filter((file) => /\.(?:[cm]?[jt]sx?)$/.test(file))
    .filter((file) => !file.startsWith(source) || isTestSource(path.relative(source, file).replaceAll(path.sep, "/")))
  const runtimeSource = [...new Set(runtimeFiles)]
    .map((file) => fs.readFileSync(file, "utf8"))
    .join("\n")
    .toLowerCase()
  if (!runtimeSource.includes("domainry_min_control_gap_px") || !runtimeSource.includes("getboundingclientrect")) {
    fail(
      "CONTROL_SPACING_RUNTIME_GATE_MISSING",
      packagePath,
      "test:runtime must measure rendered peer controls with getBoundingClientRect and enforce DOMAINRY_MIN_CONTROL_GAP_PX = 8",
    )
  }
}

function scriptCommand(name) {
  if (fs.existsSync(path.join(project, "pnpm-lock.yaml"))) return ["pnpm", ["run", name]]
  if (fs.existsSync(path.join(project, "yarn.lock"))) return ["yarn", ["run", name]]
  if (fs.existsSync(path.join(project, "bun.lockb")) || fs.existsSync(path.join(project, "bun.lock"))) return ["bun", ["run", name]]
  return ["npm", ["run", name]]
}

function runPackageScript(name, failureCode) {
  const [command, commandArgs] = scriptCommand(name)
  const completed = spawnSync(command, commandArgs, {
    cwd: project,
    encoding: "utf8",
    stdio: "pipe",
    env: { ...process.env, CI: "1" },
    timeout: 600_000,
  })
  if (completed.error || completed.status !== 0) {
    fail(
      failureCode,
      packagePath,
      (completed.error?.message || completed.stderr || completed.stdout || `exit ${completed.status}`).trim().slice(-4000),
    )
  }
  return completed
}

let testResult = null
let typecheckResult = null
let runtimeTestResult = null
let buildResult = null
if (packageJson && !staticOnly) {
  const requiredScripts = ["typecheck", "build", "start", "test", "test:runtime"]
  for (const name of requiredScripts) {
    if (typeof packageJson.scripts?.[name] !== "string" || !packageJson.scripts[name].trim()) {
      fail("FRONTEND_REQUIRED_SCRIPT_MISSING", packagePath, `package.json has no non-empty ${name} script`)
    }
  }

  if (packageJson.scripts?.test) {
    testResult = runPackageScript("test", "FRONTEND_TEST_FAILED")
  }
  if (packageJson.scripts?.typecheck) {
    typecheckResult = runPackageScript("typecheck", "FRONTEND_TYPECHECK_FAILED")
  }

  if (runtime && packageJson.scripts?.["test:runtime"]) {
    runtimeTestResult = runPackageScript("test:runtime", "FRONTEND_RUNTIME_TEST_FAILED")
  }

  if (build && packageJson.scripts?.build) {
    buildResult = runPackageScript("build", "FRONTEND_BUILD_FAILED")
  }
}

const result = {
  status: failures.length ? "failed" : "passed",
  project,
  files_scanned: files.length,
  test: staticOnly ? "skipped" : (testResult ? "executed" : "not-executed"),
  typecheck: staticOnly ? "skipped" : (typecheckResult ? "executed" : "not-executed"),
  runtime_test: staticOnly ? "skipped" : (runtime ? (runtimeTestResult ? "executed" : "not-executed") : "not-requested"),
  build: staticOnly || !build ? "skipped" : (buildResult ? "executed" : "not-executed"),
  failures,
}
console.log(JSON.stringify(result, null, 2))
process.exit(failures.length ? 1 : 0)
