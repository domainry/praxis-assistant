import { useEffect, useRef, useState } from "react"

import { Button } from "@/components/ui/button"
import { ClipBundleImport } from "./ClipBundleImport"
import { clipBluetoothError, clipBluetoothSupported, connectClip, type ClipConnection, type ClipStatus } from "@/lib/clip-bluetooth"
import type { DraftOwner } from "@/lib/recording-drafts"

const deviceStates = new Map([
  ["IDLE", "待机"],
  ["RECORDING", "录音中"],
  ["PAUSED", "录音已暂停"],
  ["TRANSMITTING", "传输中"],
  ["WIFI_SYNC", "Wi-Fi 同步中"],
  ["ERROR", "设备异常"],
  ["OTA", "固件更新中"],
])

type Attempt = { controller: AbortController; connection?: ClipConnection; reading: boolean }

export function ClipDevices({ owner, onImported, onOpen }: {
  owner: DraftOwner; onImported: () => void; onOpen: (recordingID: string) => void
}) {
  const attempt = useRef<Attempt | null>(null)
  const [busy, setBusy] = useState(false)
  const [notice, setNotice] = useState("")
  const [error, setError] = useState("")
  const [status, setStatus] = useState<ClipStatus | null>(null)
  const supported = clipBluetoothSupported()

  useEffect(() => () => {
    attempt.current?.controller.abort()
    attempt.current = null
  }, [])

  function disconnect(message = "") {
    const previous = attempt.current
    attempt.current = null
    previous?.controller.abort()
    setStatus(null)
    setNotice("")
    setError(message)
    setBusy(false)
  }

  async function readStatus() {
    const active = attempt.current ?? { controller: new AbortController(), reading: false }
    if (active.reading) return
    active.reading = true
    attempt.current = active
    setBusy(true)
    setNotice("")
    setError("")
    try {
      const connection = active.connection ?? await connectClip(active.controller.signal, (message) => {
        if (attempt.current === active) disconnect(message)
      })
      if (attempt.current !== active) return
      if (!connection) {
        disconnect()
        setNotice("未选择 Clip。")
        return
      }
      active.connection = connection
      const updated = await connection.readStatus()
      if (attempt.current === active) setStatus(updated)
    } catch (reason) {
      if (attempt.current === active) disconnect(clipBluetoothError(reason))
    } finally {
      if (attempt.current === active) {
        active.reading = false
        setBusy(false)
      }
    }
  }

  const details = status && [
    { label: "设备名称", value: status.name },
    { label: status.serial ? "序列号" : "蓝牙地址", value: status.serial ?? status.mac ?? "设备未提供" },
    { label: "电量", value: `${status.battery}%${status.charging ? " · 充电中" : ""}` },
    { label: "固件版本", value: status.firmware },
    { label: "设备状态", value: deviceStates.get(status.state) ?? status.state },
  ]

  return <section id="devices" tabIndex={-1} className="recording-archive" aria-labelledby="devices-heading">
    <div className="archive-heading">
      <h2 id="devices-heading">设备</h2>
      <span>reSpeaker Clip</span>
    </div>
    <div className="grid min-w-0 gap-4 p-5">
      <div className="capture-actions">
        <span className="capture-state" role="status">{busy ? (status ? "正在刷新…" : "正在连接…") : status ? "已连接" : "未连接"}</span>
        {supported && (status ? <>
          <Button type="button" size="sm" variant="outline" disabled={busy} onClick={() => { void readStatus() }}>刷新状态</Button>
          <Button type="button" size="sm" variant="outline" onClick={() => disconnect()}>断开连接</Button>
        </> : <Button type="button" size="sm" disabled={busy} onClick={() => { void readStatus() }}>连接 Clip</Button>)}
      </div>
      {!supported && <p className="text-sm text-muted-foreground">请在本机或 HTTPS 地址使用支持蓝牙的 Chrome。</p>}
      {supported && !status && !busy && !error && !notice && <p className="text-sm text-muted-foreground">打开 Clip 和电脑蓝牙，再选择设备。</p>}
      {error && <p className="error-banner" role="alert">{error}</p>}
      {notice && <p className="text-sm text-muted-foreground" role="status">{notice}</p>}
      {details && <dl className="m-0 grid min-w-0 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {details.map(({ label, value }) => <div key={label} className="min-w-0 rounded-lg border px-3 py-2">
          <dt className="text-xs text-muted-foreground">{label}</dt>
          <dd className="m-0 break-words text-sm font-medium">{value}</dd>
        </div>)}
      </dl>}
      <ClipBundleImport owner={owner} onImported={onImported} onOpen={onOpen} />
    </div>
  </section>
}
