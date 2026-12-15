import { act, fireEvent, cleanup, render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { IDBFactory } from "fake-indexeddb"
import { Blob as NodeBlob } from "node:buffer"
import { createRef } from "react"
import { afterEach, expect, it, vi } from "vitest"

import { RecordingCapture, type RecordingCaptureControls } from "./RecordingCapture"
import { durableDraftSamples, openRecordingDrafts } from "./lib/recording-drafts"
import { projectClient } from "./project-client"

type CaptureMessage = { type: string; reason?: string; offset?: number; frames?: Uint8Array; tail?: Uint8Array; peak?: number }

function pcmBatch(offset: number, samples: number, value = 0): CaptureMessage {
  const audio = new Uint8Array(samples * 2)
  const view = new DataView(audio.buffer)
  for (let i = 0; i < samples; i++) view.setInt16(i * 2, value, true)
  const end = audio.byteLength - audio.byteLength % 640
  return { type: "samples", offset, frames: audio.subarray(0, end), tail: audio.subarray(end), peak: .1 }
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function setupCapture(initiallyMuted = false) {
  const commands: string[] = []
  let context: TestAudioContext | undefined
  let receiveSamples: ((event: { data: CaptureMessage }) => void) | undefined
  let processorFailed: (() => void) | undefined
  let acknowledgesStop = true
  class TestAudioContext {
    state: AudioContextState = "running"
    onstatechange: (() => void) | null = null
    audioWorklet = { addModule: async () => {} }
    resume = vi.fn(async () => { this.setState("running") })
    close = async () => {}
    createMediaStreamSource = () => ({ connect: () => ({ connect: () => {} }) })

    constructor() { context = this }

    setState(state: AudioContextState) {
      this.state = state
      this.onstatechange?.()
    }
  }
  vi.stubGlobal("indexedDB", new IDBFactory())
  vi.stubGlobal("AudioContext", TestAudioContext)
  vi.stubGlobal("AudioWorkletNode", class {
    onprocessorerror?: () => void
    port = {
      onmessage: (_event: { data: CaptureMessage }) => {},
      postMessage: (command: string | { type: "context-suspended"; observedAt: number }) => {
        commands.push(typeof command === "string" ? command : command.type)
        if (command === "pause") queueMicrotask(() => this.port.onmessage({ data: { type: "paused" } }))
        if (acknowledgesStop && (command === "stop" || command === "interrupt")) {
          const reason = command === "interrupt" ? "interrupted" : "stopped"
          queueMicrotask(() => this.port.onmessage({ data: { type: "end", reason } }))
        }
      },
      close: () => {},
    }
    constructor() {
      receiveSamples = (event) => this.port.onmessage(event)
      processorFailed = () => this.onprocessorerror?.()
    }
    disconnect = () => {}
  })
  class TestTrack extends EventTarget {
    label = "验收麦克风"
    muted = initiallyMuted
    readyState: MediaStreamTrackState = "live"
    stop = vi.fn(() => { this.readyState = "ended" })
    setMuted(muted: boolean) {
      this.muted = muted
      this.dispatchEvent(new Event(muted ? "mute" : "unmute"))
    }
  }
  const track = new TestTrack()
  const stream = { getAudioTracks: () => [track], getTracks: () => [track] }
  const microphone = vi.fn(async () => stream)
  vi.stubGlobal("navigator", {
    mediaDevices: { getUserMedia: microphone },
    locks: { request: async (_name: string, _options: LockOptions, callback: (lock: object) => Promise<void>) => callback({}) },
  })
  vi.spyOn(projectClient, "recordingLimits").mockResolvedValue({
    bytes: 1048576, seconds: 3600, capture_seconds: 3600, file_chunk_bytes: 1048576,
  })
  const user = userEvent.setup()
  const controls = createRef<RecordingCaptureControls>()
  const view = (statusTarget?: HTMLDivElement) => <RecordingCapture tenant="enterprise-a" user="operator-a"
    onSaved={vi.fn()} onOpenSaved={vi.fn()} ref={controls} statusTarget={statusTarget} />
  const { rerender } = render(view())
  fireEvent.click(screen.getByRole("button", { name: "新建录音" }))
  const consent = screen.getByRole("checkbox", { name: "我已告知参与者并取得同意" })
  const start = screen.getByRole("button", { name: "开始录音" })
  return {
    consent, start, user, microphone, track, stream, commands, controls,
    showStatusIn: (target?: HTMLDivElement) => rerender(view(target)),
    receive: (data: CaptureMessage) => receiveSamples?.({ data }),
    failProcessor: () => processorFailed?.(),
    ignoreStop: () => { acknowledgesStop = false },
    get context() {
      if (!context) throw new Error("Expected a recording audio context")
      return context
    },
  }
}

it("keeps recoverable recordings available while retrying an unreadable server draft", async () => {
  const readable = { id: "readable-capture", title: "可找回的录音", recorded_at: 1, samples: 480_000, revision: "a".repeat(64) }
  vi.spyOn(projectClient, "captureRecoveries")
    .mockResolvedValueOnce({ items: [readable], unavailable: 1 })
    .mockResolvedValueOnce({ items: [readable, { ...readable, id: "repaired-capture", title: "已恢复的草稿" }], unavailable: 0 })
  const { user } = setupCapture()
  await user.click(screen.getByRole("button", { name: "关闭录音设置" }))
  expect(await screen.findByText("有 1 条服务端录音草稿暂时无法读取。")).toBeVisible()
  expect(await screen.findByRole("button", { name: "找回录音" })).toBeEnabled()
  await user.click(screen.getByRole("button", { name: "重试读取草稿" }))
  expect(await screen.findByText("已恢复的草稿")).toBeVisible()
  expect(screen.queryByText("有 1 条服务端录音草稿暂时无法读取。")).not.toBeInTheDocument()
})

it.each([
  { trigger: "processor", endReason: "capture_failed", notice: "录音采集异常，已保存此前的音频。" },
  { trigger: "timeout", endReason: "capture_failed", notice: "录音采集异常，已保存此前的音频。" },
  { trigger: "microphone", endReason: "device_ended", notice: "麦克风采集已中断，音频截止于中断前。" },
])("preserves the samples and records the $trigger ending", async ({ trigger, endReason, notice }) => {
  vi.stubGlobal("Blob", NodeBlob)
  const capture = setupCapture()
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("录音中")
  const storage = await openRecordingDrafts({ tenant: "enterprise-a", user: "operator-a" })
  try {
    act(() => capture.receive(pcmBatch(0, 2048)))
    if (trigger === "processor") act(() => capture.failProcessor())
    else if (trigger === "microphone") act(() => {
      capture.track.readyState = "ended"
      capture.track.dispatchEvent(new Event("ended"))
    })
    else {
      capture.ignoreStop()
      await capture.user.click(screen.getByRole("button", { name: "停止并保存" }))
    }
    await screen.findByText(notice, undefined, { timeout: 2500 })
    const [draft] = await storage.list()
    expect(draft).toMatchObject({ samples: 2048, sealed: true, timeline: { end_reason: endReason } })
  } finally {
    storage.close()
  }
})

it.each(["limit", "device_ended", "deferred", "logout"])("keeps the offline draft save decision after %s", async (ending) => {
  vi.stubGlobal("Blob", NodeBlob)
  const capture = setupCapture()
  Object.defineProperty(navigator, "onLine", { value: false })
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("录音中")

  act(() => capture.receive(pcmBatch(0, 2048)))
  if (ending === "logout") {
    await act(async () => { expect(await capture.controls.current?.checkpointBeforeLogout()).toBe(true) })
  } else {
    act(() => {
      if (ending === "device_ended") {
        capture.track.readyState = "ended"
        capture.track.dispatchEvent(new Event("ended"))
      } else {
        capture.receive({ type: "end", reason: "limit" })
      }
    })
    await screen.findByText("等待联网保存")
    if (ending === "deferred") {
      await capture.user.click(screen.getByRole("button", { name: "稍后保存" }))
      await screen.findByRole("button", { name: "保存到工作台" })
    }
  }

  const drafts = await openRecordingDrafts({ tenant: "enterprise-a", user: "operator-a" })
  try {
    const [draft] = await drafts.list()
    expect(draft).toMatchObject({ sealed: true, samples: 2048, resumeSave: ending === "limit" || ending === "device_ended" })
  } finally {
    drafts.close()
  }
})

it("defaults both recording options on and respects an explicit opt-out", async () => {
  const { consent, start, user, microphone } = setupCapture()
  const preview = screen.getByRole("checkbox", { name: "录制中预览转录" })
  expect(consent).toBeChecked()
  expect(preview).toBeChecked()
  expect(screen.queryByText("选择录音场合")).toBeNull()
  await waitFor(() => expect(start).toBeEnabled())
  await user.click(consent)
  expect(start).toBeDisabled()
  await user.click(consent)
  await user.click(preview)
  expect(preview).not.toBeChecked()
  await user.click(start)
  await user.click(await screen.findByRole("button", { name: "停止并保存" }))
  await screen.findByText("没有采集到音频，请检查麦克风后重试。")
  await waitFor(() => expect(consent).toBeEnabled())

  expect(consent).toBeChecked()
  expect(preview).toBeChecked()
  expect(screen.getByRole("button", { name: "开始录音" })).toBeEnabled()
  expect(microphone).toHaveBeenCalledTimes(1)
})

it("cancels microphone permission on logout and stops a stream that arrives later", async () => {
  const capture = setupCapture()
  let grant = () => {}
  const pending = new Promise<typeof capture.stream>((resolve) => { grant = () => resolve(capture.stream) })
  capture.microphone.mockReturnValueOnce(pending)
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await waitFor(() => expect(capture.microphone).toHaveBeenCalledTimes(1))
  await act(async () => { expect(await capture.controls.current?.checkpointBeforeLogout()).toBe(true) })
  expect(screen.getByText("就绪")).toBeVisible()
  expect(capture.consent).toBeChecked()

  await act(async () => { grant() })
  expect(capture.track.stop).toHaveBeenCalledTimes(1)
  expect(screen.queryByText("录音中")).not.toBeInTheDocument()
})

it("cancels opening from the capture controls and closes a late stream", async () => {
  const capture = setupCapture()
  let grant = () => {}
  capture.microphone.mockReturnValueOnce(new Promise<typeof capture.stream>((resolve) => {
    grant = () => resolve(capture.stream)
  }))
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await waitFor(() => expect(capture.microphone).toHaveBeenCalledTimes(1))
  await capture.user.click(screen.getByRole("button", { name: "取消开录" }))
  await screen.findByText("就绪")
  expect(capture.consent).toBeChecked()
  await act(async () => { grant() })
  expect(capture.track.stop).toHaveBeenCalledTimes(1)
  expect(screen.queryByText("录音中")).not.toBeInTheDocument()
})

it("does not start recording an ended track after microphone setup", async () => {
  const capture = setupCapture()
  capture.track.readyState = "ended"
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("麦克风在开录前已断开，请重新连接后重试。")
  expect(screen.queryByRole("button", { name: "停止并保存" })).not.toBeInTheDocument()
  const drafts = await openRecordingDrafts({ tenant: "enterprise-a", user: "operator-a" })
  try {
    await waitFor(async () => expect(await drafts.list()).toEqual([]))
  } finally {
    drafts.close()
  }
})

it("recovers a suspended audio context and only resumes the processor after a manual pause", async () => {
  const capture = setupCapture()
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("录音中")

  act(() => capture.context.setState("suspended"))
  expect(screen.getByText("采集中断")).toBeVisible()
  capture.context.resume.mockRejectedValueOnce(new Error("Synthetic audio resume failure"))
  await capture.user.click(screen.getByRole("button", { name: "继续录音" }))
  await screen.findByText("暂时无法恢复麦克风采集。请重试继续录音，或停止并保存。")
  expect(screen.getByRole("button", { name: "停止并保存" })).toBeEnabled()
  await capture.user.click(screen.getByRole("button", { name: "继续录音" }))
  await screen.findByText("录音中")
  expect(capture.commands).toEqual(["context-suspended"])

  await capture.user.click(screen.getByRole("button", { name: "暂停录音" }))
  await screen.findByText("已暂停")
  act(() => capture.context.setState("suspended"))
  expect(screen.getByText("已暂停")).toBeVisible()
  await capture.user.click(screen.getByRole("button", { name: "继续录音" }))
  await screen.findByText("录音中")
  expect(capture.context.resume).toHaveBeenCalledTimes(4)
  expect(capture.commands).toEqual(["context-suspended", "pause", "context-suspended", "resume"])
})

it("shows a muted microphone as interrupted without resuming a manual pause", async () => {
  const capture = setupCapture(true)
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("采集中断")
  expect(screen.getByText("麦克风暂时没有输入。请检查设备，或停止并保存。")).toBeVisible()
  expect(screen.getByRole("button", { name: "继续录音" })).toBeDisabled()
  expect(screen.getByRole("button", { name: "停止并保存" })).toBeEnabled()

  act(() => capture.track.setMuted(false))
  expect(screen.getByText("采集中断")).toBeVisible()
  act(() => capture.receive({ type: "input-restored" }))
  await screen.findByText("录音中")
  await capture.user.click(screen.getByRole("button", { name: "暂停录音" }))
  await screen.findByText("已暂停")
  act(() => capture.track.setMuted(true))
  act(() => capture.track.setMuted(false))
  expect(screen.getByText("已暂停")).toBeVisible()
  expect(capture.commands).toEqual(["mute", "unmute", "pause", "mute", "unmute"])
})

it("checkpoints audio when the processor reports missing input while the microphone is still live", async () => {
  vi.stubGlobal("Blob", NodeBlob)
  const capture = setupCapture()
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("录音中")
  const storage = await openRecordingDrafts({ tenant: "enterprise-a", user: "operator-a" })
  try {
    act(() => capture.receive(pcmBatch(0, 2048, 3000)))
    expect((await storage.list()).map(durableDraftSamples)).toEqual([0])
    act(() => capture.receive({ type: "input-missing" }))
    expect(screen.getByText("采集中断")).toBeVisible()
    expect(screen.getByRole("meter", { name: "麦克风电平" })).toHaveAttribute("value", "0")
    await waitFor(async () => expect((await storage.list()).map(durableDraftSamples)).toEqual([2048]))
    expect(capture.track.muted).toBe(false)
    expect(capture.context.state).toBe("running")
    act(() => capture.receive({ type: "input-restored" }))
    expect(screen.getByText("录音中")).toBeVisible()
  } finally {
    storage.close()
  }
})

it("saves the processor tail reported after the context suspends", async () => {
  vi.stubGlobal("Blob", NodeBlob)
  const capture = setupCapture()
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("录音中")
  const storage = await openRecordingDrafts({ tenant: "enterprise-a", user: "operator-a" })
  try {
    act(() => capture.receive(pcmBatch(0, 2048)))
    act(() => capture.context.setState("suspended"))
    expect(capture.commands).toEqual(["samples-received", "context-suspended"])
    await waitFor(async () => expect((await storage.list()).map(durableDraftSamples)).toEqual([2048]))
    act(() => {
      capture.receive(pcmBatch(1920, 128 + 577))
      capture.receive({ type: "checkpointed" })
    })
    await waitFor(async () => expect((await storage.list()).map(durableDraftSamples)).toEqual([2625]))
    expect(screen.getByText("采集中断")).toBeVisible()
    expect(capture.context.state).toBe("suspended")
  } finally {
    storage.close()
  }
})

it("saves the worklet tail when the page becomes hidden and keeps recording", async () => {
  vi.stubGlobal("Blob", NodeBlob)
  const capture = setupCapture()
  const visibility = vi.spyOn(document, "visibilityState", "get").mockReturnValue("visible")
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await screen.findByText("录音中")
  const storage = await openRecordingDrafts({ tenant: "enterprise-a", user: "operator-a" })
  try {
    act(() => capture.receive(pcmBatch(0, 2048)))
    expect((await storage.list()).map(durableDraftSamples)).toEqual([0])
    visibility.mockReturnValue("hidden")
    act(() => document.dispatchEvent(new Event("visibilitychange")))
    expect(capture.commands).toEqual(["samples-received", "checkpoint"])
    act(() => {
      capture.receive(pcmBatch(1920, 128 + 577))
      capture.receive({ type: "checkpointed" })
    })
    await waitFor(async () => expect((await storage.list()).map(durableDraftSamples)).toEqual([2625]))

    visibility.mockReturnValue("visible")
    act(() => document.dispatchEvent(new Event("visibilitychange")))
    act(() => capture.receive(pcmBatch(2560, 65 + 2048)))
    expect(capture.commands).toEqual(["samples-received", "checkpoint", "samples-received", "samples-received"])
    expect(capture.context.state).toBe("running")
    expect(screen.getByText("录音中")).toBeVisible()
  } finally {
    storage.close()
  }
})

it("minimizes and reopens the same recording, including notes and pause state", async () => {
  const capture = setupCapture()
  expect(screen.getByRole("dialog", { name: "麦克风录音" })).toBeVisible()
  await waitFor(() => expect(capture.start).toBeEnabled())
  await capture.user.click(capture.start)
  await capture.user.type(await screen.findByRole("textbox", { name: "重点备注" }), "交付日期")
  await capture.user.click(screen.getByRole("button", { name: "收起录音窗口" }))
  expect(screen.queryByRole("dialog")).toBeNull()
  expect(screen.queryByRole("button", { name: "新建录音" })).toBeNull()
  expect(capture.track.stop).not.toHaveBeenCalled()
  await capture.user.click(screen.getByRole("button", { name: "展开录音窗口，录音中" }))
  expect(screen.getByRole("textbox", { name: "重点备注" })).toHaveValue("交付日期")
  await capture.user.click(screen.getByRole("button", { name: "标重点" }))
  await capture.user.click(screen.getByRole("button", { name: "暂停录音" }))
  await screen.findByRole("button", { name: "继续录音" })
  await capture.user.keyboard("{Escape}")
  await capture.user.click(screen.getByRole("button", { name: "展开录音窗口，已暂停" }))
  expect(screen.getByText(/★ .*交付日期/)).toBeVisible()
  expect(screen.getByRole("button", { name: "继续录音" })).toBeEnabled()
  expect(capture.microphone).toHaveBeenCalledTimes(1)
  await capture.user.click(screen.getByRole("button", { name: "停止并保存" }))
  await screen.findByText("没有采集到音频，请检查麦克风后重试。")
})

it("keeps the shell link in sync with capture state and removes it after stopping", async () => {
  const statusTarget = document.body.appendChild(document.createElement("div"))
  try {
    const capture = setupCapture()
    expect(statusTarget).toBeEmptyDOMElement()
    await waitFor(() => expect(capture.start).toBeEnabled())
    await capture.user.click(capture.start)
    await capture.user.click(await screen.findByRole("button", { name: "收起录音窗口" }))
    capture.showStatusIn(statusTarget)
    expect(await screen.findByRole("link", { name: "返回录音控制，录音中" })).toHaveAttribute("href", "#overview")
    await capture.user.click(screen.getByRole("link", { name: "返回录音控制，录音中" }))
    capture.showStatusIn()
    expect(statusTarget).toBeEmptyDOMElement()
    await capture.user.click(screen.getByRole("button", { name: "暂停录音" }))
    await screen.findByRole("button", { name: "继续录音" })
    capture.showStatusIn(statusTarget)
    expect(screen.queryByRole("dialog")).toBeNull()
    expect(await screen.findByRole("link", { name: "返回录音控制，已暂停" })).toBeVisible()
    capture.showStatusIn()
    await capture.user.click(screen.getByRole("button", { name: "停止并保存" }))
    await waitFor(() => expect(statusTarget).toBeEmptyDOMElement())
  } finally {
    statusTarget.remove()
  }
})
