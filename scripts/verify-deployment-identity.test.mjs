import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { it } from "node:test";
import { fileURLToPath } from "node:url";
import { gzipSync } from "node:zlib";

const checker = fileURLToPath(new URL("verify-deployment-identity.mjs", import.meta.url));
const schema = fileURLToPath(new URL("../deploy/runtime.env.schema.json", import.meta.url));
const entrypoint = fileURLToPath(new URL("cloud-entrypoint.sh", import.meta.url));
const productionEnvironment = fileURLToPath(new URL("../deploy/production/runtime.env", import.meta.url));

it("requires actual voiceprint readiness even when transcription is healthy", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-inference-health-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const path = join(root, "health.json");
  const check = health => {
    writeFileSync(path, JSON.stringify(health));
    return spawnSync(process.execPath, [checker, "voiceprint-health", path], { encoding: "utf8" });
  };
  assert.equal(check({ status: "ok", voiceprint_ready: true }).status, 0);
  for (const health of [{ status: "ok" }, { status: "ok", voiceprint_ready: false }, { status: "loading", voiceprint_ready: true }]) {
    const result = check(health);
    assert.equal(result.status, 1);
    assert.match(result.stderr, /has not loaded the voiceprint quality model/);
  }
});

it("checks the missing production database against the entrypoint's structured error", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-startup-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const log = join(root, "startup.log");
  const result = spawnSync("/bin/sh", [entrypoint], {
    env: { PATH: process.env.PATH, APP_ENV: "production", TELEMETRY_EXPORTER: "", RUNTIME_ENV_FILE: productionEnvironment },
    encoding: "utf8",
  });
  assert.equal(result.status, 1);
  writeFileSync(log, result.stderr);
  const check = code => spawnSync(process.execPath, [checker, "startup-error", log, code], { encoding: "utf8" });
  assert.equal(check("recorder.production_database_required").status, 0);
  assert.equal(check("recorder.production_database_driver_invalid").status, 1);
  writeFileSync(log, "DATABASE_URL or DATABASE_DSN is required for a production release\n");
  assert.equal(check("recorder.production_database_required").status, 1);
});

it("verifies that the mounted capture receipt belongs to the fixture and preserves its first chunk time", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-capture-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const evidencePath = join(root, "evidence.json");
  const receiptPath = join(root, "capture.json");
  const evidence = {
    capture_storage_key: "a".repeat(64), wav_sha256: "b".repeat(64), pcm_sha256: "c".repeat(64),
    saved_at: 1797116405000, duration_ms: 2000, timeline: { gaps: [{ after_samples: 16000, duration_ms: 375, kind: "pause" }] },
  };
  const receipt = {
    audio: { storage_key: evidence.capture_storage_key, wav_sha256: evidence.wav_sha256, duration_ms: evidence.duration_ms },
    complete: { timeline: evidence.timeline }, chunks: [{ sequence: 0, offset: 0, sha256: evidence.pcm_sha256 }],
    first_chunk_received_at: 1797116404321,
  };
  writeFileSync(evidencePath, JSON.stringify(evidence));
  const run = (command, ...args) => spawnSync(process.execPath, [checker, command, ...args], { encoding: "utf8" });
  assert.equal(run("capture-key", evidencePath).stdout.trim(), evidence.capture_storage_key);
  const check = value => {
    writeFileSync(receiptPath, JSON.stringify(value));
    return run("capture-receipt", evidencePath, receiptPath);
  };
  const valid = check(receipt);
  assert.equal(valid.status, 0, valid.stderr);
  assert.equal(Number(valid.stdout), receipt.first_chunk_received_at);
  for (const invalid of [undefined, evidence.saved_at + 1, "1797116404321"]) {
    const rejected = check({ ...receipt, first_chunk_received_at: invalid });
    assert.equal(rejected.status, 1);
    assert.match(rejected.stderr, /valid first chunk timestamp/);
  }
  const wrongRecording = check({ ...receipt, audio: { ...receipt.audio, wav_sha256: "d".repeat(64) } });
  assert.equal(wrongRecording.status, 1);
  assert.match(wrongRecording.stderr, /does not match the verified deployment recording/);
});

it("accepts PostgreSQL DSNs in production and rejects file databases and ambiguous sources", () => {
  const check = overrides => {
    const result = spawnSync("/bin/sh", [entrypoint], {
      env: { PATH: process.env.PATH, APP_ENV: "production", TELEMETRY_EXPORTER: "",
        RUNTIME_ENV_FILE: productionEnvironment, DATABASE_DRIVER: "postgres", ...overrides },
      encoding: "utf8",
    });
    assert.equal(result.status, 1);
    return JSON.parse(result.stderr).error_code;
  };
  // After database checks pass, stop at the missing Enterprise SSO setting.
  for (const dsn of [{ DATABASE_DSN_FILE: "/unused" }, { DATABASE_DSN: "postgresql://local.invalid/fixture" }]) {
    assert.equal(check(dsn), "recorder.sso_missing");
    assert.equal(check({ ...dsn, DATABASE_DRIVER: "sqlite" }), "recorder.production_database_driver_invalid");
    assert.equal(check({ ...dsn, APP_DB_PATH: "legacy.db" }), "recorder.production_database_path_invalid");
    assert.equal(check({ ...dsn, DATABASE_URL_FILE: "/unused" }), "recorder.database_sources_conflict");
  }
  assert.equal(check({ DATABASE_URL_FILE: "/unused" }), "recorder.production_database_driver_invalid");
});

it("reports missing or conflicting production Enterprise SSO configuration before starting the gateway", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-identity-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const log = join(root, "startup.log");
  const baseEnv = {
    PATH: process.env.PATH,
    APP_ENV: "production",
    TELEMETRY_EXPORTER: "",
    DATABASE_DRIVER: "postgres",
    DATABASE_DSN_FILE: "/unused",
    RUNTIME_ENV_FILE: productionEnvironment,
  };
  const ssoServiceEnv = {
    IDENTITY_ENDPOINT: "https://enterprise.invalid",
    IDENTITY_ISSUER: "https://enterprise.invalid",
    IDENTITY_TENANT_ID: "tenant-fixture",
    IDENTITY_REDIRECT_URLS: "https://recorder.invalid/callback",
  };
  const expectStartupError = (overrides, code) => {
    const result = spawnSync("/bin/sh", [entrypoint], { env: { ...baseEnv, ...overrides }, encoding: "utf8" });
    assert.equal(result.status, 1);
    assert.ok(!result.stderr.includes("cloud-entrypoint.sh"));
    writeFileSync(log, result.stderr);
    const check = spawnSync(process.execPath, [checker, "startup-error", log, code], { encoding: "utf8" });
    assert.equal(check.status, 0, check.stderr);
  };
  expectStartupError({}, "recorder.sso_missing");
  expectStartupError(ssoServiceEnv, "recorder.sso_missing");
  expectStartupError({
    ...ssoServiceEnv,
    IDENTITY_BROWSER_APPLICATION_CREDENTIAL: "fixture-credential",
    IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE: "/unused-credential",
  }, "recorder.sso_credential_conflict");
});

it("validates a local PostgreSQL DSN from either its file or environment variable", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-postgres-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const path = join(root, "local.env");
  const settings = "APP_ENV=development\nDATABASE_DRIVER=postgres\n";
  const uri = "postgresql://local.invalid/fixture";
  const check = text => {
    writeFileSync(path, settings + text);
    return spawnSync(process.execPath, [checker, "local-postgres", path], { encoding: "utf8" });
  };
  writeFileSync(join(root, "private-dsn"), uri + "\n", { mode: 0o600 });
  assert.equal(check("DATABASE_DSN_FILE=private-dsn\n").status, 0);
  assert.equal(check(`DATABASE_DSN=${uri}\n`).status, 0);
  assert.equal(check("DATABASE_DSN_FILE=missing-dsn\n").status, 1);
  assert.equal(check(`DATABASE_DSN=${uri}\nDATABASE_DSN_FILE=private-dsn\n`).status, 1);
  const wrongScheme = check("DATABASE_DSN=mysql://placeholder.invalid/fixture\n");
  assert.equal(wrongScheme.status, 1);
  assert.doesNotMatch(wrongScheme.stderr, /placeholder/);
});

it("rejects the default schema of the shared local PostgreSQL database", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-shared-database-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const path = join(root, "local.env");
  const check = (dsn, schemaSetting = "") => {
    writeFileSync(path, `APP_ENV=development\nDATABASE_DRIVER=postgres\nDATABASE_DSN=${dsn}\n${schemaSetting}`);
    return spawnSync(process.execPath, [checker, "local-postgres", path], { encoding: "utf8" });
  };
  const shared = "postgresql://local.invalid/praxis_recorder";
  for (const dsn of [shared, "postgresql://local.invalid/%70raxis_recorder", "postgresql://local.invalid/fixture?dbname=praxis_recorder",
    "postgresql://local.invalid/fixture?database=praxis_recorder", "postgresql://local.invalid/"]) {
    for (const schemaSetting of ["", "DATABASE_SCHEMA=public\n", "DATABASE_SCHEMA=recorder_enterprise\n", "DATABASE_SCHEMA=RECORDER_ENTERPRISE\n"]) {
      const result = check(dsn, schemaSetting);
      assert.equal(result.status, 1);
      assert.match(result.stderr, /isolated DATABASE_SCHEMA/);
      assert.doesNotMatch(result.stderr, /local\.invalid/);
    }
  }
  assert.equal(check(shared, "DATABASE_SCHEMA=qa_release\n").status, 0);
  assert.equal(check("postgresql://local.invalid:5432,fallback.invalid:5432/fixture", "DATABASE_SCHEMA=public\n").status, 0);
  assert.equal(check(shared + "?dbname=fixture").status, 0);
});

it("checks the production PostgreSQL target and stages its CA and DSN together", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-production-postgres-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const path = join(root, "production.env");
  const staging = join(root, "staging");
  mkdirSync(staging, { mode: 0o700 });
  const run = (...args) => spawnSync(process.execPath, [checker, ...args], { encoding: "utf8" });
  const dsn = join(root, "dsn");
  const ca = join(root, "ca.pem");
  writeFileSync(path, "APP_ENV=production\nDATABASE_DRIVER=postgres\nDATABASE_DSN_FILE=dsn\nDATABASE_SSL_ROOT_CERT=ca.pem\n");
  writeFileSync(ca, "fixture-root-certificate");
  for (const uri of ["fixture?sslmode=disable", "fixture?sslmode=require", "fixture?sslmode=verify-full&sslmode=disable",
    "praxis_recorder?sslmode=verify-full", "fixture?sslmode=verify-full&dbname=praxis_recorder"]) {
    writeFileSync(dsn, "postgresql://private.invalid/" + uri);
    const result = run("production-database", path);
    assert.equal(result.status, 1);
    assert.doesNotMatch(result.stderr, /private\.invalid/);
  }
  writeFileSync(dsn, "postgresql://private.invalid/fixture?sslmode=verify-full");
  assert.equal(run("stage-environment", schema, path, staging, "/run/secrets").status, 0);
  writeFileSync(dsn, "changed");
  writeFileSync(ca, "changed");
  assert.equal(run("production-database", join(staging, "verifier.env")).status, 0);
  assert.equal(readFileSync(join(staging, "secret-files", "DATABASE_SSL_ROOT_CERT"), "utf8"), "fixture-root-certificate");
  assert.match(readFileSync(join(staging, "container-secrets.env"), "utf8"), /DATABASE_SSL_ROOT_CERT=\/run\/secrets\/DATABASE_SSL_ROOT_CERT/);
});

it("checks the same PostgreSQL secret file snapshot that will be mounted in both containers", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-postgres-snapshot-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const path = join(root, "local.env");
  const dsn = join(root, "dsn");
  const staging = join(root, "staging");
  mkdirSync(staging, { mode: 0o700 });
  writeFileSync(path, "APP_ENV=development\nDATABASE_DRIVER=postgres\nDATABASE_DSN_FILE=dsn\n");
  writeFileSync(dsn, "postgresql://local.invalid/fixture\n", { mode: 0o600 });
  const run = (...args) => spawnSync(process.execPath, [checker, ...args], { encoding: "utf8" });
  assert.equal(run("stage-environment", schema, path, staging, "/run/recorder-deployment-secrets").status, 0);
  writeFileSync(dsn, "postgresql://local.invalid/praxis_recorder\n");
  assert.equal(run("local-postgres", path).status, 1);
  assert.equal(run("local-postgres", join(staging, "verifier.env")).status, 0);
});

it("mounts a private snapshot and scans both normal and compressed logs for the same value", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-secrets-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const run = (command, ...args) => spawnSync(process.execPath, [checker, command, schema, ...args], { encoding: "utf8" });
  const source = join(root, "private.env");
  const key = join(root, "voice key.txt");
  const staging = join(root, "staging");
  const logs = join(root, "logs");
  const credential = join(root, "credential.json");
  const value = "synthetic-mounted-voiceprint-key";
  const browserCredential = "synthetic-enterprise-browser-credential";
  const enterprisePassword = "synthetic-initial-password";
  mkdirSync(staging, { mode: 0o700 });
  mkdirSync(logs);
  writeFileSync(source, `RECORDER_VOICEPRINT_KEY_FILE=voice key.txt\nIDENTITY_BROWSER_APPLICATION_CREDENTIAL=${browserCredential}\n`);
  writeFileSync(key, `${value}\n`);
  writeFileSync(credential, JSON.stringify({ tenant_id: "test", login_id: "test@example.invalid",
    initial_password: enterprisePassword, must_change_password: true }));

  const staged = run("stage-environment", source, staging, "/run/recorder-deployment-secrets");
  assert.equal(staged.status, 0, staged.stderr);
  assert.equal(staged.stdout, "");
  const mounted = join(staging, "secret-files", "RECORDER_VOICEPRINT_KEY");
  const containerOverrides = readFileSync(join(staging, "container-secrets.env"), "utf8");
  assert.equal(containerOverrides, "RECORDER_VOICEPRINT_KEY_FILE=/run/recorder-deployment-secrets/RECORDER_VOICEPRINT_KEY");
  assert.equal(readFileSync(mounted, "utf8"), `${value}\n`);
  assert.equal(readFileSync(join(staging, "runtime.env"), "utf8"), readFileSync(source, "utf8"));
  writeFileSync(key, "replacement-source-value\n");

  const scan = () => run("scan-logs", join(staging, "verifier.env"), credential, logs);
  const normal = join(logs, "runtime.log");
  writeFileSync(normal, "workspace ready\n");
  assert.equal(scan().status, 0);
  writeFileSync(normal, `failed: ${browserCredential}\n`);
  const direct = scan();
  assert.equal(direct.status, 1);
  assert.match(direct.stderr, /IDENTITY_BROWSER_APPLICATION_CREDENTIAL/);
  assert.ok(!direct.stderr.includes(browserCredential));
  writeFileSync(normal, `failed: ${enterprisePassword}\n`);
  const identity = scan();
  assert.equal(identity.status, 1);
  assert.match(identity.stderr, /Enterprise verification password/);
  assert.ok(!identity.stderr.includes(enterprisePassword));
  writeFileSync(normal, "workspace ready\n");
  writeFileSync(join(logs, "runtime.log.gz"), gzipSync(JSON.stringify({ leaked: value }) + "\n"));
  const file = scan();
  assert.equal(file.status, 1);
  assert.match(file.stderr, /RECORDER_VOICEPRINT_KEY/);
  assert.ok(!file.stderr.includes(value));
});

it("rejects an unavailable file before running the production image without revealing its path", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-secrets-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const source = join(root, "private.env");
  writeFileSync(source, "RECORDER_VOICEPRINT_KEY_FILE=private-missing-file\n");
  const result = spawnSync(process.execPath, [checker, "stage-environment", schema, source, root, "/run/recorder-deployment-secrets"],
    { encoding: "utf8" });
  assert.equal(result.status, 1);
  assert.match(result.stderr, /Cannot read the configured RECORDER_VOICEPRINT_KEY_FILE file/);
  assert.ok(!result.stderr.includes("private-missing-file"));
});

it("stages the exact calibration and acceptance report bytes as read-only files", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-voice-reports-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const staging = join(root, "staged");
  mkdirSync(staging, { mode: 0o700 });
  const source = join(root, "release.env");
  const reports = [
    ["RECORDER_VOICE_MATCH_CALIBRATION_REPORT_FILE", "calibration report.json", '{ "status": "passed" }\n'],
    ["RECORDER_VOICE_MATCH_ACCEPTANCE_REPORT_FILE", "acceptance report.json", '{ "scope": "acceptance" }\n'],
  ];
  for (const [, name, contents] of reports) writeFileSync(join(root, name), contents);
  writeFileSync(source, reports.map(([variable, name]) => `${variable}=${name}`).join("\n"));
  const result = spawnSync(process.execPath, [checker, "stage-environment", schema, source, staging, "/run/recorder-deployment-secrets"],
    { encoding: "utf8" });
  assert.equal(result.status, 0, result.stderr);
  const overrides = readFileSync(join(staging, "container-secrets.env"), "utf8");
  const verifier = readFileSync(join(staging, "verifier.env"), "utf8");
  for (const [variable, name, contents] of reports) {
    writeFileSync(join(root, name), "{}\n");
    const snapshot = join(staging, "secret-files", variable);
    assert.equal(readFileSync(snapshot, "utf8"), contents);
    assert.ok(overrides.split("\n").includes(`${variable}=/run/recorder-deployment-secrets/${variable}`));
    assert.ok(verifier.split("\n").includes(`${variable}=${snapshot}`));
  }
});

it("rejects incompatible speech fixtures before sending an upload", t => {
  const root = mkdtempSync(join(tmpdir(), "recorder-release-speech-"));
  t.after(() => rmSync(root, { recursive: true, force: true }));
  const expected = /standard PCM 16-bit, 16 kHz, mono speech WAV/;
  const path = join(root, "synthetic-stereo.wav");
  const wav = Buffer.alloc(48);
  wav.write("RIFF", 0);
  wav.writeUInt32LE(wav.length - 8, 4);
  wav.write("WAVEfmt ", 8);
  wav.writeUInt32LE(16, 16);
  wav.writeUInt16LE(1, 20);
  wav.writeUInt16LE(2, 22);
  wav.writeUInt32LE(16000, 24);
  wav.writeUInt32LE(64000, 28);
  wav.writeUInt16LE(4, 32);
  wav.writeUInt16LE(16, 34);
  wav.write("data", 36);
  wav.writeUInt32LE(4, 40);
  writeFileSync(path, wav);
  const result = spawnSync(process.execPath, [checker, "prepare-recording", "http://127.0.0.1:0",
    join(root, "unused-credential"), join(root, "unused-evidence"), path], { encoding: "utf8" });
  assert.equal(result.status, 1);
  assert.match(result.stderr, expected);
  assert.doesNotMatch(result.stderr, /synthetic-stereo/);
});
