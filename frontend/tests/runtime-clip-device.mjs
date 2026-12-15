import { signInEnterprise } from "./enterprise-sso.mjs"
import assert from "node:assert/strict"
import { readFile, writeFile } from "node:fs/promises"

import { chromium } from "playwright-core"

const origin = process.env.DOMAINRY_RUNTIME_ORIGIN
const credentialPath = process.env.DOMAINRY_RUNTIME_CREDENTIAL
assert.ok(origin && credentialPath, "Runtime origin and credential file are required")
const credential = JSON.parse(await readFile(credentialPath, "utf8"))
const browser = await chromium.launch({ channel: "chrome" })

function installClip() {
  const serviceUUID = "6e400001-b5a3-f393-e0a9-e50e24dcca9e"
  const commandUUID = "6e400002-b5a3-f393-e0a9-e50e24dcca9e"
  const responseUUID = "6e400003-b5a3-f393-e0a9-e50e24dcca9e"
  const control = { mode: "cancel", connections: 0, queries: [], battery: 73, serial: "SC24A03100012", charging: false }
  const deviceName = 'Clip 测试{"甲"}'

  Object.defineProperty(navigator, "bluetooth", { configurable: true, value: {
    async requestDevice({ filters, optionalServices }) {
      if (!filters.some((entry) => entry.namePrefix === "Clip ") || !optionalServices.includes(serviceUUID)) {
        throw new Error("The chosen Clip must authorize the command service")
      }
      if (control.mode === "cancel") throw new DOMException("Chooser cancelled", "NotFoundError")
      if (control.mode === "denied") throw new DOMException("Bluetooth unavailable", "NotAllowedError")
      const device = new EventTarget()
      const notifications = new EventTarget()
      let subscribed = false
      notifications.startNotifications = async () => {
        subscribed = true
        return notifications
      }
      const command = {
        async writeValueWithoutResponse(value) {
          if (!subscribed || !device.gatt.connected) throw new Error("Responses must be subscribed before writing")
          const query = new TextDecoder().decode(value)
          control.queries.push(query)
          const data = {
            "AT+GSTAT": { data: { device: deviceName, state: "IDLE", battery: control.battery, charging: control.charging } },
            "AT+SN?": { data: { mac: "AA:BB:CC:DD:EE:FF", sn: control.serial } },
            "AT+VERSION": { firmware: "0.1.5" },
          }[query]
          if (!data) throw new Error(`Unexpected Clip command ${query}`)
          if (control.mode === "timeout") return
          const payload = control.mode === "invalid" ? "{invalid}" :
            JSON.stringify({ event: "button", data: { label: "忽略 {事件}" } }) + JSON.stringify({ ok: true, ...data })
          const bytes = new TextEncoder().encode(payload)
          for (let offset = 0; offset < bytes.length; offset += 7) {
            const fragment = bytes.slice(offset, offset + 7)
            notifications.value = new DataView(fragment.buffer)
            notifications.dispatchEvent(new Event("characteristicvaluechanged"))
          }
        },
      }
      device.name = "Clip 0123"
      device.gatt = {
        connected: false,
        async connect() {
          control.connections++
          this.connected = true
          return this
        },
        disconnect() {
          if (!this.connected) return
          this.connected = false
          control.connections--
          device.dispatchEvent(new Event("gattserverdisconnected"))
        },
        async getPrimaryService(uuid) {
          if (uuid !== serviceUUID) throw new DOMException("Service not found", "NotFoundError")
          return { async getCharacteristic(characteristic) {
            if (characteristic === commandUUID) return command
            if (characteristic === responseUUID) return notifications
            throw new DOMException("Characteristic not found", "NotFoundError")
          } }
        },
      }
      control.drop = () => device.gatt.disconnect()
      return device
    },
  } })
  window.clipTest = control
}

async function login(page) {
  await page.goto(origin)
  await signInEnterprise(page, credential)
}

async function verify(viewport) {
  const context = await browser.newContext({ viewport })
  await context.addInitScript(installClip)
  const page = await context.newPage()
  try {
    await login(page)
    const nav = page.getByRole("navigation")
    if (viewport.width < 768) await page.locator('[aria-controls="primary-navigation"]').click()
    await nav.getByRole("link", { name: "设备", exact: true }).click()
    const panel = page.getByRole("region", { name: "设备", exact: true })
    await page.waitForFunction(() => location.hash === "#devices" && document.activeElement?.id === "devices")
    const connect = panel.getByRole("button", { name: "连接 Clip", exact: true })
    await panel.getByText("未连接", { exact: true }).waitFor()
    assert.equal(await page.evaluate(() => window.clipTest.connections), 0)

    await connect.click()
    await panel.getByText("未选择 Clip。", { exact: true }).waitFor()
    await page.evaluate(() => { window.clipTest.mode = "denied" })
    await connect.click()
    await panel.getByRole("alert").filter({ hasText: "无法访问蓝牙" }).waitFor()
    await page.evaluate(() => { window.clipTest.mode = "ok" })
    await connect.click()
    await panel.getByText("已连接", { exact: true }).waitFor()
    await panel.getByText('Clip 测试{"甲"}', { exact: true }).waitFor()
    for (const value of ["SC24A03100012", "0.1.5", "73%", "待机"]) {
      await panel.getByText(value, { exact: true }).waitFor()
    }

    await page.evaluate(() => { Object.assign(window.clipTest, { battery: 4, serial: null, charging: true }) })
    await panel.getByRole("button", { name: "刷新状态", exact: true }).click()
    await panel.getByText("4% · 充电中", { exact: true }).waitFor()
    await panel.getByText("AA:BB:CC:DD:EE:FF", { exact: true }).waitFor()
    assert.ok(await panel.evaluate((element) => {
      const bounds = element.getBoundingClientRect()
      return bounds.left >= 0 && bounds.right <= innerWidth && element.scrollWidth <= element.clientWidth
        && document.documentElement.scrollWidth === innerWidth
    }), `Device panel overflows at ${viewport.width}px`)

    await page.evaluate(() => window.clipTest.drop())
    await panel.getByRole("alert").filter({ hasText: "连接已中断" }).waitFor()
    await panel.getByText("未连接", { exact: true }).waitFor()
    await connect.click()
    await panel.getByText("已连接", { exact: true }).waitFor()
    await panel.getByRole("button", { name: "断开连接", exact: true }).click()
    await panel.getByText("未连接", { exact: true }).waitFor()
    assert.equal(await panel.getByRole("alert").count(), 0)
    assert.equal(await page.evaluate(() => window.clipTest.connections), 0)
    assert.deepEqual(await page.evaluate(() => window.clipTest.queries), Array.from({ length: 3 }, () => ["AT+GSTAT", "AT+VERSION", "AT+SN?"]).flat())

    if (viewport.width >= 768) {
      for (const [mode, message] of [["invalid", "无法读取"], ["timeout", "读取超时"]]) {
        await page.evaluate((value) => { window.clipTest.mode = value }, mode)
        await connect.click()
        await panel.getByRole("alert").filter({ hasText: message }).waitFor()
        assert.equal(await page.evaluate(() => window.clipTest.connections), 0)
      }
      await page.evaluate(() => { window.clipTest.mode = "ok" })
      await connect.click()
      await panel.getByText("已连接", { exact: true }).waitFor()
      await page.getByRole("button", { name: "退出登录", exact: true }).click()
      await page.getByRole("button", { name: "使用公司账号单点登录", exact: true }).waitFor()
      assert.equal(await page.evaluate(() => window.clipTest.connections), 0)
    }
    return { viewport, navigationFocus: true, noHorizontalOverflow: true, cancelledAndDenied: true, refreshAndReconnect: true, unexpectedDisconnect: true }
  } finally {
    await context.close()
  }
}

try {
  const viewports = []
  for (const viewport of [{ width: 1440, height: 760 }, { width: 390, height: 760 }]) {
    viewports.push(await verify(viewport))
  }
  const context = await browser.newContext()
  await context.addInitScript(() => Object.defineProperty(navigator, "bluetooth", { value: undefined }))
  const page = await context.newPage()
  await login(page)
  await page.getByRole("navigation").getByRole("link", { name: "设备", exact: true }).click()
  const disabledPanel = page.getByRole("region", { name: "设备", exact: true })
  await disabledPanel.getByText(/使用支持蓝牙的 Chrome/).waitFor()
  assert.equal(await disabledPanel.getByRole("button", { name: "连接 Clip" }).count(), 0)
  const report = {
    runtime: origin, chrome: browser.version(), hardware: "simulated GATT in Chrome", viewports,
    fragmentedUtf8: true, mixedNotifications: true, malformedResponse: true, commandTimeout: true,
    disconnectOnLogout: true, unsupportedBrowser: true, gattWrites: ["AT+GSTAT", "AT+VERSION", "AT+SN?"],
  }
  if (process.env.RECORDER_CLIP_EVIDENCE) await writeFile(process.env.RECORDER_CLIP_EVIDENCE, `${JSON.stringify(report, null, 2)}\n`)
  console.log(JSON.stringify(report))
} finally {
  await browser.close()
}
