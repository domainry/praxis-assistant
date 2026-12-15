#!/usr/bin/env node
import { existsSync, readFileSync } from "node:fs"

const options = new Map()
for (let index = 2; index < process.argv.length; index += 2) {
  options.set(process.argv[index], process.argv[index + 1] ?? "")
}
const origin = (options.get("--origin") ?? "").replace(/\/$/, "")
const credentialPath = options.get("--credential") ?? ""
if (!origin || !credentialPath) throw new Error("--origin and --credential are required")

const deadline = Date.now() + 60_000
let ready = false
while (Date.now() < deadline) {
  try {
    const response = await fetch(origin + "/ready")
    if (response.ok) {
      ready = true
      break
    }
  } catch {}
  await new Promise((resolve) => setTimeout(resolve, 250))
}
if (!ready) throw new Error("Runtime did not become ready within 60 seconds")

while (!existsSync(credentialPath) && Date.now() < deadline) {
  await new Promise((resolve) => setTimeout(resolve, 100))
}
if (!existsSync(credentialPath)) throw new Error("initial tenant credential file was not delivered")

const credential = JSON.parse(readFileSync(credentialPath, "utf8"))
for (const key of ["tenant_id", "login_id", "initial_password"]) {
  if (!credential[key]) throw new Error("initial credential is missing " + key)
}
console.log(JSON.stringify({ status: "ready", credential: "delivered" }))
