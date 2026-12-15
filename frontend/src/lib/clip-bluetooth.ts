const serviceUUID = "6e400001-b5a3-f393-e0a9-e50e24dcca9e"
const commandUUID = "6e400002-b5a3-f393-e0a9-e50e24dcca9e"
const responseUUID = "6e400003-b5a3-f393-e0a9-e50e24dcca9e"

interface ClipCharacteristic extends EventTarget {
  value?: DataView
  startNotifications(): Promise<ClipCharacteristic>
  writeValueWithoutResponse(value: Uint8Array<ArrayBuffer>): Promise<void>
}

interface ClipGatt {
  connected: boolean
  connect(): Promise<ClipGatt>
  disconnect(): void
  getPrimaryService(uuid: string): Promise<{
    getCharacteristic(uuid: string): Promise<ClipCharacteristic>
  }>
}

interface ClipDevice extends EventTarget {
  gatt?: ClipGatt
  name?: string
}

type ClipNavigator = Navigator & {
  bluetooth?: {
    requestDevice(options: {
      filters: ({ namePrefix: string } | { services: string[] })[]
      optionalServices: string[]
    }): Promise<ClipDevice>
  }
}

export type ClipStatus = {
  name: string
  serial: string | null
  mac: string | null
  firmware: string
  state: string
  battery: number
  charging: boolean
}

export type ClipConnection = {
  readStatus(): Promise<ClipStatus>
}

class ClipBluetoothError extends Error {}

const disconnectedMessage = "Clip 蓝牙连接已中断，请检查设备后重新连接。"
const invalidResponse = "Clip 返回了无法读取的设备信息，请重新连接。"

export function clipBluetoothSupported() {
  return window.isSecureContext && typeof (navigator as ClipNavigator).bluetooth?.requestDevice === "function"
}

export function clipBluetoothError(error: unknown) {
  if (error instanceof ClipBluetoothError) return error.message
  if (error instanceof DOMException) {
    if (error.name === "NotAllowedError" || error.name === "SecurityError") {
      return "无法访问蓝牙，请检查系统和浏览器的蓝牙权限。"
    }
    if (error.name === "NotFoundError") {
      return "无法读取 Clip 的蓝牙服务，请检查设备型号和固件。"
    }
  }
  return "无法读取 Clip。请确认设备已开机、在附近，且未被其他应用占用。"
}

type ClipMessage = Record<string, unknown>

function object(value: unknown): ClipMessage | undefined {
  return typeof value === "object" && value !== null && !Array.isArray(value) ? value as ClipMessage : undefined
}

function nonempty(value: unknown) {
  return typeof value === "string" && value.trim() ? value.trim() : null
}

// BLE can split an object anywhere and send events and responses in the same notification.
// The firmware does not delimit messages with newlines.
function createNotificationDecoder() {
  const decoder = new TextDecoder("utf-8", { fatal: true })
  let buffer = ""
  let offset = 0
  let depth = 0
  let quoted = false
  let escaped = false

  function receive(value: DataView, emit: (message: ClipMessage) => void) {
    buffer += decoder.decode(value, { stream: true })
    while (offset < buffer.length) {
      const character = buffer[offset++]
      if (depth === 0 && character.trim() === "") {
        buffer = buffer.slice(offset)
        offset = 0
        continue
      }
      if (depth === 0 && character !== "{") throw new Error(invalidResponse)
      if (escaped) escaped = false
      else if (quoted && character === "\\") escaped = true
      else if (character === '"') quoted = !quoted
      else if (!quoted && character === "{") depth++
      else if (!quoted && character === "}") depth--

      if (offset > 4096) throw new Error(invalidResponse)
      if (depth === 0) {
        const message = JSON.parse(buffer.slice(0, offset)) as ClipMessage
        buffer = buffer.slice(offset)
        offset = 0
        emit(message)
      }
    }
  }
  return { receive }
}

type StatusCommand = "AT+GSTAT" | "AT+VERSION" | "AT+SN?"

export async function connectClip(signal: AbortSignal, onDisconnected: (message: string) => void): Promise<ClipConnection | null> {
  const bluetooth = (navigator as ClipNavigator).bluetooth
  if (!clipBluetoothSupported() || !bluetooth) throw new ClipBluetoothError("请在本机或 HTTPS 地址使用支持蓝牙的 Chrome。")
  let device: ClipDevice
  try {
    // v0.1.5 advertises a "Clip XXXX" name. Match it even if the service UUID is absent in the scan result.
    device = await bluetooth.requestDevice({
      filters: [{ namePrefix: "Clip " }, { services: [serviceUUID] }],
      optionalServices: [serviceUUID],
    })
  } catch (error) {
    if (error instanceof DOMException && error.name === "NotFoundError") return null
    throw error
  }
  signal.throwIfAborted()
  const gatt = device.gatt
  if (!gatt) throw new ClipBluetoothError("找不到所选设备的蓝牙连接，请重新选择 Clip。")

  const decoder = createNotificationDecoder()
  const encoder = new TextEncoder()
  const link = new AbortController()
  let responses: ClipCharacteristic | undefined
  let pending: ((message: ClipMessage) => void) | undefined
  let ready = false

  function close(message?: string) {
    if (link.signal.aborted) return
    const reason = new ClipBluetoothError(message ?? disconnectedMessage)
    link.abort(reason)
    responses?.removeEventListener("characteristicvaluechanged", notification)
    device.removeEventListener("gattserverdisconnected", disconnected)
    signal.removeEventListener("abort", cancelled)
    if (gatt?.connected) gatt.disconnect()
    if (ready && message) onDisconnected(message)
  }

  function cancelled() { close() }
  function disconnected() { close(disconnectedMessage) }

  function notification() {
    if (!responses?.value || link.signal.aborted) return
    try {
      decoder.receive(responses.value, (message) => {
        if ("event" in message) return
        if (typeof message.ok !== "boolean") throw new Error(invalidResponse)
        const response = pending
        pending = undefined
        response?.(message)
      })
    } catch {
      close(invalidResponse)
    }
  }

  signal.addEventListener("abort", cancelled, { once: true })
  device.addEventListener("gattserverdisconnected", disconnected)

  async function whileConnected<T>(run: () => Promise<T>, milliseconds: number, message: string) {
    link.signal.throwIfAborted()
    let stop: () => void = () => undefined
    const ended = new Promise<never>((_, reject) => {
      stop = () => reject(link.signal.reason)
      link.signal.addEventListener("abort", stop, { once: true })
    })
    const timer = window.setTimeout(() => close(message), milliseconds)
    try {
      return await Promise.race([ended, run()])
    } finally {
      link.signal.removeEventListener("abort", stop)
      window.clearTimeout(timer)
    }
  }

  try {
    const setup = async () => {
      await gatt.connect()
      if (link.signal.aborted && gatt.connected) gatt.disconnect()
      link.signal.throwIfAborted()
      const service = await gatt.getPrimaryService(serviceUUID)
      const command = await service.getCharacteristic(commandUUID)
      responses = await service.getCharacteristic(responseUUID)
      link.signal.throwIfAborted()
      responses.addEventListener("characteristicvaluechanged", notification)
      await responses.startNotifications()
      return command
    }
    const command = await whileConnected(setup, 20_000, "Clip 连接超时，请打开设备蓝牙后重试。")
    ready = true

    async function request(query: StatusCommand) {
      try {
        const message = await whileConnected(async () => {
          const reply = new Promise<ClipMessage>((resolve) => { pending = resolve })
          const [received] = await Promise.all([reply, command.writeValueWithoutResponse(encoder.encode(query))])
          return received
        }, 5_000, "Clip 状态读取超时，请重新连接。")
        if (!message.ok) throw new ClipBluetoothError("Clip 拒绝了状态查询，请检查固件后重新连接。")
        return message
      } finally {
        pending = undefined
      }
    }

    let reading = false
    return {
      async readStatus() {
        if (reading) throw new ClipBluetoothError("正在读取 Clip 状态。")
        reading = true
        try {
          const status = object((await request("AT+GSTAT")).data)
          const firmware = nonempty((await request("AT+VERSION")).firmware)
          const identity = object((await request("AT+SN?")).data)
          const battery = status?.battery
          const state = nonempty(status?.state)
          if (!state || !firmware || !identity || typeof battery !== "number" || !Number.isInteger(battery)
            || battery < 0 || battery > 100 || typeof status?.charging !== "boolean") {
            throw new ClipBluetoothError(invalidResponse)
          }
          return {
            name: nonempty(status.device) ?? device.name ?? "reSpeaker Clip",
            serial: nonempty(identity.sn), mac: nonempty(identity.mac),
            firmware, battery, state, charging: status.charging,
          }
        } catch (error) {
          close()
          throw error
        } finally {
          reading = false
        }
      },
    }
  } catch (error) {
    close()
    throw error
  }
}
