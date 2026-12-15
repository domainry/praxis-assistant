import { expect, test } from "vitest"

import { clipImportKey, clipVolumeTime, readClipBundle, readClipImportSettings, saveClipImportSettings } from "./lib/clip-bundle"

function file(name: string, parts: BlobPart[], directory = "Clip") {
  const value = new File(parts, name)
  Object.defineProperty(value, "webkitRelativePath", { value: `${directory}/${name}` })
  return value
}

const payload = {
  format: "recorder-clip-bundle-v1", clip_archive_sha256: "a".repeat(64),
  file_chunk_bytes: 1 << 20, sample_rate: 16000, channels: 1, sample_width: 2, duration_ms: 40,
  parts: [{ file: "0001.wav", start_ms: 0, end_ms: 20 }, { file: "0002.wav", start_ms: 20, end_ms: 40 }]
    .map((part, index) => ({
      ...part, title: `Clip 分卷 ${index + 1}`, upload_id: "clip-v1-" + String(index + 1).repeat(64),
      file_bytes: 684, fingerprint: String(index + 1).repeat(64),
    })),
}

test("reads the exact top-level bundle and keeps the exported upload keys", async () => {
  const manifest = file("manifest.json", [JSON.stringify(payload)])
  const files = [
    file("0002.wav", [new Uint8Array(684)]), manifest, file("0001.wav", [new Uint8Array(684)]),
    file("0001.wav", [new Uint8Array(684)], "Clip/previous"),
  ]
  const bundle = await readClipBundle(files)
  expect(bundle.parts.map(({ uploadID }) => uploadID)).toEqual(payload.parts.map(({ upload_id }) => upload_id))
  expect(bundle.parts.map(({ file }) => file.webkitRelativePath)).toEqual(["Clip/0001.wav", "Clip/0002.wav"])
  expect(bundle.parts.map(({ startMS }) => clipVolumeTime(1000, startMS))).toEqual([1000, 1020])
  await expect(readClipBundle(files.filter((item) => item.webkitRelativePath !== "Clip/0001.wav"))).rejects.toThrow("全部 WAV")
})

test("resumes only the original bundle and keeps its time and occasion scoped to the importing account", async () => {
  const waves = [file("0001.wav", [new Uint8Array(684)]), file("0002.wav", [new Uint8Array(684)])]
  async function read(manifest = payload) {
    return readClipBundle([file("manifest.json", [JSON.stringify(manifest)]), ...waves])
  }
  const bundle = await read()
  const owner = { tenant: "tenant", user: "operator" }
  const key = clipImportKey(owner, bundle)
  const settings = { recordedAt: 1000, occasion: { id: "occasion", title: "现场讨论" } }
  try {
    saveClipImportSettings(key, bundle, settings)
    expect(readClipImportSettings(key, await read())).toEqual(settings)
    expect(readClipImportSettings(clipImportKey({ ...owner, user: "another" }, bundle), bundle)).toBeUndefined()
    const changed = await read({ ...payload, clip_archive_sha256: "b".repeat(64) })
    expect(() => readClipImportSettings(key, changed)).toThrow("原分卷目录")
    expect(() => clipVolumeTime(253_402_300_799_990, 20)).toThrow("开始时间")
    expect(clipVolumeTime(undefined, 20)).toBeUndefined()
  } finally {
    localStorage.removeItem(key)
  }
})

test("rejects missing, repeated, and discontinuous volumes before sending audio", async () => {
  const waves = [file("0001.wav", [new Uint8Array(684)]), file("0002.wav", [new Uint8Array(684)])]
  for (const part of [{ upload_id: payload.parts[0].upload_id }, { start_ms: 0 }, { file_bytes: 640 }]) {
    const parts = [payload.parts[0], { ...payload.parts[1], ...part }]
    await expect(readClipBundle([file("manifest.json", [JSON.stringify({ ...payload, parts })]), ...waves])).rejects.toThrow("全部 WAV")
  }
})
