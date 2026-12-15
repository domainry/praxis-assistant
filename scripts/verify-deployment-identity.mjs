import { createHash, randomUUID } from "node:crypto";
import { chmodSync, mkdirSync, readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { setTimeout as wait } from "node:timers/promises";
import { isDeepStrictEqual } from "node:util";
import { gunzipSync } from "node:zlib";

const recordId = /^rec_[0-9a-f]{32}$/;
const pcmSampleRate = 16000;
const pcmBytesPerMillisecond = pcmSampleRate * 2 / 1000;

function readEnvironment(path) {
  return parseEnvironment(readFileSync(path, "utf8"));
}

function parseEnvironment(source) {
  const variables = new Map();
  for (const row of source.split(/\r?\n/)) {
    const line = row.trimStart();
    if (!line || line.startsWith("#")) continue;
    const separator = line.indexOf("=");
    if (separator === -1) {
      if (Object.hasOwn(process.env, line)) variables.set(line, process.env[line]);
    } else {
      variables.set(line.slice(0, separator), line.slice(separator + 1));
    }
  }
  return variables;
}

function deploymentVariables(schemaPath) {
  return JSON.parse(readFileSync(schemaPath, "utf8")).variables;
}

function readSecretFile(envPath, path, variable) {
  let data;
  try {
    const absolute = resolve(dirname(envPath), path);
    if (statSync(absolute).isFile()) data = readFileSync(absolute);
  } catch {
    throw new Error(`Cannot read the configured ${variable} file`);
  }
  if (!data) throw new Error(`Cannot read the configured ${variable} file`);
  if (!data.toString("utf8").trim()) throw new Error(`The configured ${variable} file is empty`);
  return data;
}

function stageEnvironment(schemaPath, envPath, directory, mountPath) {
  if ((statSync(directory).mode & 0o077) !== 0) throw new Error("Deployment verification requires a private staging directory");
  const source = readFileSync(envPath, "utf8");
  const environment = parseEnvironment(source);
  const localOverrides = [];
  const containerOverrides = [];
  const secrets = join(directory, "secret-files");
  mkdirSync(secrets, { mode: 0o700 });
  for (const { name, secret, secret_file_variable: secretFile, file_mount: fileMount } of deploymentVariables(schemaPath)) {
    const fileVariable = fileMount ? name : secret ? secretFile : undefined;
    if (!fileVariable) continue;
    const path = environment.get(fileVariable)?.trim();
    if (!path) continue;
    if (!fileMount && environment.get(name)?.trim()) throw new Error(`Configure either ${name} or ${fileVariable}`);
    const staged = join(secrets, name);
    writeFileSync(staged, readSecretFile(envPath, path, fileVariable), { mode: 0o600, flag: "wx" });
    // The enclosing host directory is private. Docker mounts only this
    // directory read-only, where the image's non-root user must read the files.
    chmodSync(staged, 0o444);
    localOverrides.push(`${fileVariable}=${staged}`);
    containerOverrides.push(`${fileVariable}=${mountPath}/${name}`);
  }
  chmodSync(secrets, 0o755);
  writeFileSync(join(directory, "runtime.env"), source, { mode: 0o600, flag: "wx" });
  writeFileSync(join(directory, "verifier.env"), `${source}\n${localOverrides.join("\n")}\n`, { mode: 0o600, flag: "wx" });
  writeFileSync(join(directory, "container-secrets.env"), containerOverrides.join("\n"), { mode: 0o600, flag: "wx" });
}

function verifyDatabaseEnvironment(envPath, local) {
  const environment = readEnvironment(envPath);
  const driver = environment.get("DATABASE_DRIVER")?.trim();
  if (!local && (!driver || driver === "mysql")) return;
  if (local && (environment.get("APP_ENV")?.trim() !== "development" || driver !== "postgres")) {
    throw new Error("Local PostgreSQL verification requires APP_ENV=development and DATABASE_DRIVER=postgres");
  }
  if (!local && (driver !== "postgres" || !["production", "prod"].includes(environment.get("APP_ENV")?.trim() || "production"))) {
    throw new Error("Expected a production database driver and APP_ENV=production");
  }
  const inline = environment.get("DATABASE_DSN")?.trim();
  const file = environment.get("DATABASE_DSN_FILE")?.trim();
  if (Boolean(inline) === Boolean(file) || environment.get("DATABASE_URL")?.trim() || environment.get("DATABASE_URL_FILE")?.trim()) {
    throw new Error("Configure exactly one of DATABASE_DSN and DATABASE_DSN_FILE for PostgreSQL verification");
  }
  const dsn = file ? readSecretFile(envPath, file, "DATABASE_DSN_FILE").toString("utf8").trim() : inline;
  if (!/^postgres(?:ql)?:\/\//.test(dsn)) {
    throw new Error("Deployment verification requires a PostgreSQL connection URI");
  }
  const [address, ...query] = dsn.split("#", 1)[0].split("?");
  const params = new URLSearchParams(query.join("?"));
  if (!local && (params.getAll("sslmode").length !== 1 || !["verify-full", "verify-ca"].includes(params.get("sslmode")))) {
    throw new Error("PostgreSQL production verification requires certificate verification in the DSN");
  }
  // pgx applies the database query parameter after the URI path. Extract the
  // path without parsing the authority, which may contain multiple hosts.
  let path;
  try {
    path = decodeURIComponent(address.replace(/^postgres(?:ql)?:\/\/[^/]*/, "")).replace(/^\/+/, "");
  } catch {
    throw new Error("The PostgreSQL connection URI has an invalid database path");
  }
  const overrides = [params.get("dbname"), params.get("database")].filter(value => value !== null);
  const databases = overrides.length ? overrides : [path];
  const schema = environment.get("DATABASE_SCHEMA")?.trim();
  const normalizedSchema = schema?.toLowerCase();
  if ((!normalizedSchema || normalizedSchema === "public" || normalizedSchema === "recorder_enterprise") && databases.some(database => !database || database === "praxis_recorder")) {
    throw new Error("Release verification against praxis_recorder requires an isolated DATABASE_SCHEMA; use an explicitly named disposable database to verify public or recorder_enterprise");
  }
}

function requireStartupError(logPath, code) {
  for (const line of readFileSync(logPath, "utf8").split(/\r?\n/)) {
    let entry;
    try {
      entry = JSON.parse(line);
    } catch {
      continue;
    }
    if (entry?.event === "recorder_deployment_start_failed" && entry.level === "error" && entry.error_code === code &&
        typeof entry.error_message === "string" && entry.error_message.trim()) return;
  }
  throw new Error("The image did not emit the expected structured startup error");
}

function readCredential(path) {
  const value = JSON.parse(readFileSync(path, "utf8"));
  if (typeof value.tenant_id !== "string" || !value.tenant_id ||
      typeof value.login_id !== "string" || !value.login_id ||
      typeof value.initial_password !== "string" || !value.initial_password) {
    throw new Error("Invalid Enterprise verification account");
  }
  return value;
}

function request(origin, path, options) {
  return fetch(new URL(path, origin), {
    redirect: "error", cache: "no-store", signal: AbortSignal.timeout(10_000), ...options,
  });
}

async function workspaceHeaders(origin, credential) {
  const { browserSession } = await import("../frontend/tests/enterprise-sso.mjs");
  const { session } = await browserSession(origin, credential);
  if (!session.access_token || session.tenant_id !== credential.tenant_id) {
    throw new Error("Invalid Recorder Enterprise session");
  }
  return { Authorization: `Bearer ${session.access_token}`, "X-Tenant-ID": credential.tenant_id,
    "X-Domainry-Product-Surface": "business_workspace" };
}

function sha256(value) {
  return createHash("sha256").update(value).digest("hex");
}

async function readRecordingEvidence(origin, recording, headers) {
  if (!recordId.test(recording)) throw new Error("Invalid deployment recording identifier");
  const path = `/api/recordings/${recording}`;
  const [rowResponse, timelineResponse, audio] = await Promise.all([
    request(origin, path, { headers }),
    request(origin, `${path}/capture-timeline`, { headers }),
    request(origin, `${path}/audio`, { headers }),
  ]);
  if (!rowResponse.ok || !timelineResponse.ok || audio.status !== 200 || audio.headers.get("Content-Type") !== "audio/wav") {
    throw new Error("The deployment recording, capture timeline or WAV could not be read");
  }
  const { id, title, source, saved_at, duration_ms } = await rowResponse.json();
  const timeline = await timelineResponse.json();
  const wav = Buffer.from(await audio.arrayBuffer());
  if (id !== recording || source !== "microphone" || saved_at <= 0 || wav.length < 1024 ||
      wav.toString("ascii", 0, 4) !== "RIFF" || wav.toString("ascii", 8, 12) !== "WAVE" || wav.toString("ascii", 36, 40) !== "data") {
    throw new Error("The deployment recording metadata or standard WAV is invalid");
  }
  const offset = wav.length - 1024;
  const tail = await request(origin, `${path}/audio`, { headers: { ...headers, Range: `bytes=${offset}-` } });
  if (tail.status !== 206 || tail.headers.get("Content-Range") !== `bytes ${offset}-${wav.length - 1}/${wav.length}` ||
      !Buffer.from(await tail.arrayBuffer()).equals(wav.subarray(offset))) {
    throw new Error("The deployment recording did not return the matching WAV range");
  }
  return { id, title, source, saved_at, duration_ms, timeline, pcm_sha256: sha256(wav.subarray(44)), wav_sha256: sha256(wav) };
}

function readSpeechPCM(path) {
  const headerBytes = 44;
  const maximum = pcmSampleRate * 2 * 30 + headerBytes;
  const stats = statSync(path);
  const invalid = new Error("Use a standard PCM 16-bit, 16 kHz, mono speech WAV of at most 30 seconds");
  if (!stats.isFile() || stats.size <= headerBytes || stats.size > maximum) throw invalid;
  const wav = readFileSync(path);
  const bytes = wav.length - headerBytes;
  if (wav.toString("ascii", 0, 4) !== "RIFF" || wav.readUInt32LE(4) !== wav.length - 8 ||
      wav.toString("ascii", 8, 16) !== "WAVEfmt " || wav.readUInt32LE(16) !== 16 ||
      wav.readUInt16LE(20) !== 1 || wav.readUInt16LE(22) !== 1 || wav.readUInt32LE(24) !== pcmSampleRate ||
      wav.readUInt32LE(28) !== pcmSampleRate * 2 || wav.readUInt16LE(32) !== 2 || wav.readUInt16LE(34) !== 16 ||
      wav.toString("ascii", 36, 40) !== "data" || wav.readUInt32LE(40) !== bytes || bytes % 2 !== 0) {
    throw invalid;
  }
  return wav.subarray(headerBytes);
}

async function readSpeechTranscript(origin, recording, headers) {
  const deadline = Date.now() + 180_000;
  const path = `/api/recordings/${recording.id}/transcript`;
  while (Date.now() < deadline) {
    const response = await request(origin, path, { headers });
    if (!response.ok) throw new Error("The deployment recording transcript could not be read");
    const transcript = await response.json();
    if (transcript.status === "failed") {
      const code = transcript.failure_code;
      const outcome = typeof code === "string" && /^[a-z0-9_.]+$/.test(code) ? ` (${code})` : "";
      throw new Error(`Inference failed for the deployment speech fixture${outcome}`);
    }
    if (transcript.status === "succeeded") {
      if (!Array.isArray(transcript.items) || transcript.items.length === 0 || transcript.has_next) {
        throw new Error("The deployment speech fixture did not produce a complete transcript on one page");
      }
      if (transcript.items.some(({ id, start_ms, end_ms, text }) => !recordId.test(id) || typeof text !== "string" || !text.trim() ||
          !Number.isSafeInteger(start_ms) || !Number.isSafeInteger(end_ms) || start_ms < 0 || end_ms <= start_ms || end_ms > recording.duration_ms)) {
        throw new Error("Inference returned an invalid transcript segment for the deployment speech fixture");
      }
      return transcript.items;
    }
    await wait(1000);
  }
  throw new Error("The deployment speech fixture did not finish transcription in time");
}

function transcriptEvidence(items) {
  const segments = items.map(({ id, start_ms, end_ms, text, speaker_local_id }) =>
    ({ id, start_ms, end_ms, text_sha256: sha256(text), speaker_local_id }));
  return { segments: segments.length, speakers: new Set(segments.map(segment => segment.speaker_local_id).filter(Boolean)).size,
    sha256: sha256(JSON.stringify(segments)) };
}

function verifyVoiceprintHealth(path) {
  const health = JSON.parse(readFileSync(path, "utf8"));
  if (health?.status !== "ok" || health.voiceprint_ready !== true) {
    throw new Error("The deployment inference service has not loaded the voiceprint quality model");
  }
}

async function readVoiceprintEvidence(origin, recording, contact, id, headers) {
  if (!recordId.test(id) || !recordId.test(contact)) throw new Error("Invalid deployment voiceprint identity");
  const path = `/api/voiceprints/${id}`;
  const row = await request(origin, path, { headers });
  const source = row.ok ? await row.json() : {};
  const { segment_id, start_ms, end_ms, model_revision } = source;
  if (source.id !== id || source.contact_id !== contact || source.recording_id !== recording.id || source.status !== "registered" ||
      !recordId.test(segment_id) || typeof model_revision !== "string" || !model_revision.trim() ||
      !Number.isSafeInteger(start_ms) || !Number.isSafeInteger(end_ms) || start_ms < 0 ||
      end_ms - start_ms < 2200 || end_ms > recording.duration_ms) {
    throw new Error("The deployment voiceprint did not reference a registered sample from the fixture recording");
  }
  const audio = await request(origin, `${path}/audio`, { headers });
  if (!audio.ok || audio.headers.get("Content-Type") !== "audio/wav") throw new Error("The deployment voiceprint sample could not be played");
  const wav = Buffer.from(await audio.arrayBuffer());
  if (wav.length < 44 || wav.toString("ascii", 0, 4) !== "RIFF" || wav.toString("ascii", 8, 12) !== "WAVE" ||
      wav.toString("ascii", 36, 40) !== "data" || wav.readUInt32LE(40) !== wav.length - 44) {
    throw new Error("The deployment voiceprint did not return a standard WAV sample");
  }
  return { id, contact, segment_id, start_ms, end_ms, model_revision, pcm_sha256: sha256(wav.subarray(44)) };
}

async function registerVoiceprint(origin, recording, items, headers, fixture) {
  const candidates = items.filter(row => row.speaker_local_id && row.end_ms - row.start_ms >= 2200)
    .sort((a, b) => (b.end_ms - b.start_ms) - (a.end_ms - a.start_ms));
  if (!candidates.length) throw new Error("The deployment speech fixture needs a person with a sufficiently long utterance");
  const observedSpeakers = new Set();
  for (const row of candidates) {
    if (observedSpeakers.has(row.speaker_local_id)) continue;
    observedSpeakers.add(row.speaker_local_id);
    const sample = await registerVoiceprintForSpeaker(origin, recording, row, headers, fixture, observedSpeakers.size);
    if (sample) return sample;
    await removeResource(origin, `/api/contacts/${fixture.contact}`, headers, "contact");
    delete fixture.contact;
    console.log("Deployment voiceprint quality gate rejected a speaker candidate");
  }
  throw new Error("No labelled speaker in the deployment speech fixture passed voiceprint quality checks");
}

async function registerVoiceprintForSpeaker(origin, recording, selected, headers, fixture, attempt) {
  // The verifier labels a person and grants consent. Recorder selects the stored sample.
  const path = `/api/recordings/${recording.id}`;
  const labelled = await request(origin, `${path}/speaker-label`, { method: "PUT",
    headers: { ...headers, "Content-Type": "application/json", "Idempotency-Key": randomUUID() },
    body: JSON.stringify({ segment_id: selected.id, expected_speaker: selected.speaker_local_id,
      expected_revision: selected.assignment_revision, contact_name: `Deployment voiceprint verification ${attempt}`, grant_voiceprint: true }) });
  if (!labelled.ok) throw new Error("The deployment speech fixture could not be labelled");

  const deadline = Date.now() + 90_000;
  while (Date.now() < deadline) {
    const transcript = await request(origin, `${path}/transcript`, { headers });
    if (!transcript.ok) throw new Error("The deployment voiceprint registration could not be observed");
    const row = (await transcript.json()).items.find(item => item.id === selected.id);
    if (recordId.test(row?.contact_id)) fixture.contact = row.contact_id;
    const status = row?.voice_enrollment?.status;
    if (status === "registered" && fixture.contact) {
      const list = await request(origin, `/api/contacts/${fixture.contact}/voiceprints`, { headers });
      const { items: samples } = list.ok ? await list.json() : {};
      const sample = Array.isArray(samples) && samples.find(item => item.recording_id === recording.id && item.status === "registered");
      return readVoiceprintEvidence(origin, recording, fixture.contact, sample?.id, headers);
    }
    if (status === "rejected" && fixture.contact) return null;
    if (status === "failed" || status === "cancelled") {
      throw new Error("The deployment voiceprint could not be registered from the labelled speech fixture");
    }
    await wait(1000);
  }
  throw new Error("The deployment voiceprint registration did not finish in time");
}

async function prepareRecording(origin, credentialPath, evidencePath, speechPath) {
  const pcm = speechPath ? readSpeechPCM(speechPath) : Buffer.alloc(32000 * 2);
  const samples = pcm.length / 2;
  if (!speechPath) {
    for (let index = 0; index < samples; index++) pcm.writeInt16LE((index * 37) % 2048 - 1024, index * 2);
  }
  const headers = await workspaceHeaders(origin, readCredential(credentialPath));
  const checksum = sha256(pcm);
  const capture = randomUUID();
  const path = `/api/recording-captures/${capture}`;
  const chunkResponse = await request(origin, `${path}/chunks/0`, { method: "PUT", body: pcm,
    headers: { ...headers, "Content-Type": "application/octet-stream", "X-Audio-Sample-Offset": "0",
      "X-Audio-Sample-Count": String(samples), "X-Audio-SHA256": checksum } });
  const chunk = chunkResponse.ok ? await chunkResponse.json() : {};
  if (chunk.sequence !== 0 || chunk.offset !== 0 || chunk.samples !== samples || chunk.sha256 !== checksum) {
    throw new Error("The deployment recording did not receive a matching PCM upload receipt");
  }
  const title = "Deployment audio verification";
  const timeline = { gaps: speechPath ? [] : [{ after_samples: 16000, duration_ms: 375, kind: "pause" }] };
  const completed = await request(origin, `${path}/complete`, { method: "POST", headers: { ...headers, "Content-Type": "application/json" },
    body: JSON.stringify({ title, recorded_at: Date.now(), blocks: 1, samples, timeline }), signal: AbortSignal.timeout(30_000) });
  if (completed.status !== 201) throw new Error("The deployment recording could not be saved");
  const { id, capture_id: savedCapture, samples: savedSamples } = await completed.json();
  const fixture = { id };
  try {
    if (savedCapture !== capture || savedSamples !== samples) {
      throw new Error("The deployment save receipt does not match the submitted capture and sample count");
    }
    const evidence = await readRecordingEvidence(origin, id, headers);
    if (evidence.title !== title || evidence.duration_ms !== Math.ceil(samples / 16) ||
        evidence.pcm_sha256 !== checksum || !isDeepStrictEqual(evidence.timeline, timeline)) {
      throw new Error("The saved deployment recording does not match the submitted PCM and capture timeline");
    }
    evidence.capture_storage_key = sha256(`recorder-capture-v1\0${capture}`);
    if (speechPath) {
      const items = await readSpeechTranscript(origin, evidence, headers);
      evidence.transcript = transcriptEvidence(items);
      console.log(`Deployment speech transcribed into ${evidence.transcript.segments} segments and ${evidence.transcript.speakers} speakers`);
      evidence.voiceprint = await registerVoiceprint(origin, evidence, items, headers, fixture);
      const { start_ms, end_ms, pcm_sha256 } = evidence.voiceprint;
      if (sha256(pcm.subarray(start_ms * pcmBytesPerMillisecond, end_ms * pcmBytesPerMillisecond)) !== pcm_sha256) {
        throw new Error("The deployment voiceprint audio does not match the automatically selected part of the fixture");
      }
      console.log("Deployment voiceprint registered and its selected audio matched");
    }
    writeFileSync(evidencePath, JSON.stringify(evidence) + "\n", { mode: 0o600, flag: "wx" });
  } catch (error) {
    await removeFixture(origin, fixture, headers);
    throw error;
  }
}

function readCaptureEvidence(evidencePath) {
  const evidence = JSON.parse(readFileSync(evidencePath, "utf8"));
  if (typeof evidence?.capture_storage_key !== "string" || !/^[a-f0-9]{64}$/.test(evidence.capture_storage_key)) {
    throw new Error("The deployment capture storage key is invalid");
  }
  return evidence;
}

function verifyCaptureReceipt(evidencePath, receiptPath) {
  const evidence = readCaptureEvidence(evidencePath);
  const receipt = JSON.parse(readFileSync(receiptPath, "utf8"));
  const audio = receipt?.audio;
  const chunk = receipt?.chunks?.[0];
  const received = receipt?.first_chunk_received_at;
  if (audio?.storage_key !== evidence.capture_storage_key || audio.wav_sha256 !== evidence.wav_sha256 ||
      audio.duration_ms !== evidence.duration_ms || !isDeepStrictEqual(receipt.complete?.timeline, evidence.timeline) ||
      !Array.isArray(receipt.chunks) || receipt.chunks.length !== 1 || chunk?.sequence !== 0 || chunk.offset !== 0 ||
      chunk.sha256 !== evidence.pcm_sha256) {
    throw new Error("The capture receipt does not match the verified deployment recording");
  }
  if (!Number.isSafeInteger(received) || received <= 0 || !Number.isSafeInteger(evidence.saved_at) || received > evidence.saved_at) {
    throw new Error("The deployment capture receipt does not have a valid first chunk timestamp");
  }
  console.log(received);
}

async function removeResource(origin, path, headers, resource) {
  const deleted = await request(origin, path, { method: "DELETE", body: JSON.stringify({ confirm: true }),
    headers: { ...headers, "Content-Type": "application/json", "Idempotency-Key": randomUUID() } });
  if (!deleted.ok) throw new Error(`The deployment ${resource} could not be removed`);
  const deadline = Date.now() + 180_000;
  while (Date.now() < deadline) {
    const receipt = await request(origin, `${path}/deletion`, { headers });
    if (receipt.ok && (await receipt.json()).status === "complete") return;
    await wait(1000);
  }
  throw new Error(`The deployment ${resource} deletion did not complete`);
}

async function removeFixture(origin, { id, contact }, headers) {
  if (recordId.test(id)) await removeResource(origin, `/api/recordings/${id}`, headers, "recording");
  if (recordId.test(contact)) await removeResource(origin, `/api/contacts/${contact}`, headers, "contact");
}

async function verifyRestart(origin, credentialPath, evidencePath) {
  const credential = readCredential(credentialPath);
  const headers = await workspaceHeaders(origin, credential);
  const status = await request(origin, "/api/project/status", { headers });
  if (status.status !== 200 || (await status.json()).project_key !== "verdent_recorder") {
    throw new Error("The authenticated Recorder workspace was unavailable after restart");
  }
  const { transcript, voiceprint, capture_storage_key, ...evidence } = readCaptureEvidence(evidencePath);
  try {
    const restored = await readRecordingEvidence(origin, evidence.id, headers);
    if (!isDeepStrictEqual(restored, evidence)) throw new Error("The deployment recording changed after restart");
    if (transcript) {
      const after = transcriptEvidence(await readSpeechTranscript(origin, restored, headers));
      if (!isDeepStrictEqual(after, transcript)) throw new Error("The deployment transcript changed after restart");
      console.log("Deployment transcript matched after restart");
    }
    if (voiceprint) {
      const after = await readVoiceprintEvidence(origin, restored, voiceprint.contact, voiceprint.id, headers);
      if (!isDeepStrictEqual(after, voiceprint)) throw new Error("The deployment voiceprint or its audio changed after restart");
      console.log("Deployment voiceprint and selected audio matched after restart");
    }
  } finally {
    await removeFixture(origin, { id: evidence.id, contact: voiceprint?.contact }, headers);
  }
  if (voiceprint) {
    const removed = await request(origin, `/api/voiceprints/${voiceprint.id}/audio`, { headers });
    if (removed.status !== 404) throw new Error("The deployment voiceprint sample remained accessible after deletion");
    console.log("Deployment voiceprint sample and contact removed");
  }
}

function scanLogs(schemaPath, envPath, credentialPath, ...logs) {
  const environment = readEnvironment(envPath);
  const secrets = new Map();
  for (const { name, secret, secret_file_variable: fileVariable } of deploymentVariables(schemaPath)) {
    if (!secret) continue;
    const path = environment.get(fileVariable)?.trim();
    const value = path ? readSecretFile(envPath, path, fileVariable).toString("utf8").trim() : environment.get(name)?.trim();
    secrets.set(name, value);
  }
  secrets.set("Enterprise verification password", readCredential(credentialPath).initial_password);

  function scan(path) {
    const bytes = readFileSync(path);
    const log = (path.endsWith(".gz") ? gunzipSync(bytes) : bytes).toString("utf8");
    if (/-----BEGIN (?:RSA |OPENSSH )?PRIVATE KEY-----|(?:https?|mysql|postgres(?:ql)?|redis):\/\/[^\s"'<>/:]+:[^\s"'<>@]+@/.test(log)) {
      throw new Error("A production lifecycle log exposed private key or credential URL material");
    }
    for (const [name, value] of secrets) {
      if (value?.length >= 8 && (log.includes(value) || log.includes(JSON.stringify(value).slice(1, -1)))) {
        throw new Error(`A production lifecycle log exposed ${name}`);
      }
    }
  }
  for (const directory of logs) {
    for (const entry of readdirSync(directory, { withFileTypes: true, recursive: true })) {
      if (entry.isFile()) scan(join(entry.parentPath, entry.name));
    }
  }
}

const [command, ...args] = process.argv.slice(2);
try {
  switch (command) {
    case "startup-error":
      requireStartupError(...args);
      break;
    case "local-postgres":
      verifyDatabaseEnvironment(args[0], true);
      break;
    case "production-database":
      verifyDatabaseEnvironment(args[0], false);
      break;
    case "stage-environment":
      stageEnvironment(...args);
      break;
    case "prepare-recording":
      await prepareRecording(...args);
      break;
    case "voiceprint-health":
      verifyVoiceprintHealth(...args);
      break;
    case "capture-key":
      console.log(readCaptureEvidence(...args).capture_storage_key);
      break;
    case "capture-receipt":
      verifyCaptureReceipt(...args);
      break;
    case "restart":
      await verifyRestart(...args);
      break;
    case "scan-logs":
      scanLogs(...args);
      break;
    default:
      throw new Error("Unknown deployment identity check");
  }
} catch (error) {
  // Dependency errors can contain input values. Only emit the messages above.
  if (error instanceof SyntaxError || error instanceof TypeError || error?.code || error?.cause) {
    console.error("Deployment identity check could not read or verify its inputs");
  } else {
    console.error(error.message);
  }
  process.exitCode = 1;
}
