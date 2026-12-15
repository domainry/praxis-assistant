import { signInEnterprise } from "./enterprise-sso.mjs"
import assert from "node:assert/strict"
import { readFile, writeFile } from "node:fs/promises"

import { chromium } from "playwright-core"

const DOMAINRY_MIN_CONTROL_GAP_PX = 8
const DOMAINRY_NAVIGATION_SEMANTICS_CONTRACT = "task-oriented-role-aware-v1"
const DOMAINRY_SHELL_GEOMETRY_CONTRACT = "computed-alignment-and-viewport-v1"
const DOMAINRY_LOCALE_STATE_CONTRACT = "fresh-default-isolated-switching-v1"
const DOMAINRY_LOCALE_CATALOG_CONTRACT = "complete-catalog-document-lang-v1"
const DOMAINRY_RESPONSIVE_SHELL_CONTRACT = "desktop-narrow-navigation-v1"
const DOMAINRY_ACCEPTED_DEFAULT_LOCALE = "zh-CN"
const shellCopy = JSON.parse(await readFile(new URL(`../src/locales/${DOMAINRY_ACCEPTED_DEFAULT_LOCALE}.json`, import.meta.url), "utf8"))
const shellMessageKeys = [
  "loginTitle", "loginDescription", "login", "loggingIn", "currentUser",
  "navigation", "navigationToggle", "overview", "directory", "occasions", "scenes", "contacts", "voiceprints", "devices", "loggingOut", "logout",
]
assert.deepEqual(Object.keys(shellCopy).sort(), shellMessageKeys.sort())
for (const value of Object.values(shellCopy)) assert.match(value, /\p{Script=Han}/u)

const origin = process.env.DOMAINRY_RUNTIME_ORIGIN
const credentialPath = process.env.DOMAINRY_RUNTIME_CREDENTIAL
assert.ok(origin && credentialPath, "DOMAINRY_RUNTIME_ORIGIN and DOMAINRY_RUNTIME_CREDENTIAL are required")
const credential = JSON.parse(await readFile(credentialPath, "utf8"))
const password = credential.must_change_password ? process.env.DOMAINRY_RUNTIME_NEW_PASSWORD : credential.initial_password
assert.ok(password, "The browser test needs a current password for the Runtime acceptance account")
const browserExecutable = process.env.DOMAINRY_BROWSER_EXECUTABLE
const limitedCredentialPath = process.env.RECORDER_SHELL_LIMITED_CREDENTIAL
const emptyDirectory = process.argv.includes("--empty-directory") || process.env.RECORDER_TEST_EMPTY_DIRECTORY === "true"
const shellOnly = process.argv.includes("--shell-only")
const browser = await chromium.launch({
  ...(browserExecutable ? { executablePath: browserExecutable } : { channel: "chrome" }),
  args: ["--use-fake-device-for-media-stream", "--use-fake-ui-for-media-stream"],
})
const viewports = [{ width: 1920, height: 960 }, { width: 390, height: 844 }]
const states = []
const shells = []

function button(scope, name) {
  return scope.getByRole("button", { name, exact: typeof name === "string" })
}

async function measure(page, state) {
  const result = await page.evaluate(async (minimum) => {
    window.scrollTo(0, 0)
    await document.fonts.ready
    await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
    const selector = "button, input, select, textarea, a[href], audio[controls], [role=button], [role=checkbox], [role=combobox], [role=radio], [role=switch], [role=slider], [role=tab]"
    const visible = []
    const clips = /^(auto|hidden|clip|scroll)$/
    for (const element of document.querySelectorAll(selector)) {
      if (!element.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) continue
      if (element.closest("[inert]") || element.closest("[aria-hidden=true]")) continue
      let { left, top, right, bottom } = element.getBoundingClientRect()
      for (let parent = element.parentElement; parent && parent !== document.body; parent = parent.parentElement) {
        const { overflowX, overflowY } = getComputedStyle(parent)
        if (!clips.test(overflowX) && !clips.test(overflowY)) continue
        const box = parent.getBoundingClientRect()
        if (clips.test(overflowX)) {
          const edge = box.left + parent.clientLeft
          left = Math.max(left, edge)
          right = Math.min(right, edge + parent.clientWidth)
        }
        if (clips.test(overflowY)) {
          const edge = box.top + parent.clientTop
          top = Math.max(top, edge)
          bottom = Math.min(bottom, edge + parent.clientHeight)
        }
      }
      if (left >= right || top >= bottom) continue
      const referenced = element.getAttribute("aria-labelledby")?.split(/\s+/)
        .map((id) => document.getElementById(id)?.textContent ?? "").join(" ").trim()
      const name = (element.getAttribute("aria-label") || referenced ||
        Array.from(element.labels ?? [], (label) => label.textContent?.trim()).join(" ") ||
        element.textContent?.trim() || element.getAttribute("placeholder") || element.tagName).replace(/\s+/g, " ")
      visible.push({ element, composite: element.closest("[data-control-composite]"), name, box: { left, top, right, bottom } })
    }
    let minimumGap = Infinity
    let pairs = 0
    const violations = []
    for (let i = 0; i < visible.length; i++) {
      const a = visible[i]
      for (let j = i + 1; j < visible.length; j++) {
        const b = visible[j]
        if (a.element.contains(b.element) || b.element.contains(a.element) || (a.composite && a.composite === b.composite)) continue
        const dx = Math.max(0, Math.max(a.box.left, b.box.left) - Math.min(a.box.right, b.box.right))
        const dy = Math.max(0, Math.max(a.box.top, b.box.top) - Math.min(a.box.bottom, b.box.bottom))
        const gap = Math.hypot(dx, dy)
        minimumGap = Math.min(minimumGap, gap)
        pairs++
        if (gap < minimum) {
          violations.push({ gap, first: a.name, second: b.name, first_box: a.box, second_box: b.box })
        }
      }
    }
    const overflow = Math.max(0, document.documentElement.scrollWidth - window.innerWidth)
    const overflowElements = overflow ? Array.from(document.querySelectorAll("body *"))
      .filter((element) => element.getBoundingClientRect().right > window.innerWidth)
      .map((element) => ({ element: element.tagName.toLowerCase(), class: element.getAttribute("class"), right: element.getBoundingClientRect().right }))
      .sort((a, b) => b.right - a.right).slice(0, 8) : []
    return { controls: visible.length, pairs, minimum_gap_px: Number.isFinite(minimumGap) ? minimumGap : null,
      overflow_px: overflow, overflow_elements: overflowElements, violations }
  }, DOMAINRY_MIN_CONTROL_GAP_PX)
  states.push({ width: page.viewportSize().width, state, ...result })
}

async function openPicker(page, label) {
  const trigger = button(page, label)
  await trigger.click()
  const search = trigger.page().getByRole("textbox", { name: "搜索" + label, exact: true })
  await search.waitFor()
  const id = await trigger.getAttribute("aria-controls")
  const picker = trigger.page().locator(`[id="${id}"]`)
  if (emptyDirectory) {
    await picker.getByText("没有匹配的记录。", { exact: true }).waitFor()
    assert.equal(await picker.getByRole("listitem").count(), 0)
  } else await picker.getByRole("listitem").first().waitFor()
  return picker
}

async function measureLongPickerValue(page, picker, form, state, length) {
  if (emptyDirectory) {
    await measure(page, state.split("已选择")[0] + "候选为空")
    return
  }
  const viewport = page.viewportSize()
  if (viewport.width < 768) await page.setViewportSize({ ...viewport, width: 320 })
  try {
    const value = "W".repeat(length)
    const option = picker.getByRole("listitem").first().getByRole("button")
    await option.locator(".directory-picker-option").evaluate((node, text) => { node.textContent = text }, value)
    assert.ok(await option.evaluate((element) => {
      const list = element.closest("ul")
      return list.scrollWidth <= list.clientWidth + 1 && element.getBoundingClientRect().width <= list.clientWidth + 1
    }), `${state}的候选列表出现横向滚动`)
    await option.click()
    await form.locator(".directory-picker-selection").evaluate((node, text) => { node.textContent = text }, value)
    await measure(page, state)
  } finally {
    if (viewport.width < 768) await page.setViewportSize(viewport)
  }
}

async function assertConsentFits(checkbox) {
  const { width, height, labelWidth } = await checkbox.evaluate((input) => {
    const { width, height } = input.getBoundingClientRect()
    return { width, height, labelWidth: input.closest("label").getBoundingClientRect().width }
  })
  assert.ok(width >= 16 && width <= 20 && height === width, "确认复选框占用了文字宽度")
  assert.ok(labelWidth - width >= 100, "确认文字的可用宽度不足")
}

async function verifyShell(page, viewport, permissions, measureMobileControls) {
  const nav = page.locator("[data-product-navigation]")
  const links = nav.locator("[data-product-navigation-item]")
  const toggle = button(page, shellCopy.navigationToggle)
  const logout = page.locator('[data-product-session-control="logout"]')
  const overlay = page.locator(".navigation-backdrop")
  const narrow = viewport.width < 768
  const reachableDestinations = ["overview"]
  for (const entry of ["occasion", "scene", "contact"]) {
    if (permissions.includes(entry + ".read")) reachableDestinations.push(entry + "s")
  }
  if (permissions.includes("contact.read")) reachableDestinations.push("voiceprints")
  if (permissions.includes("recording.save_audio")) reachableDestinations.push("devices")
  assert.deepEqual(await links.evaluateAll((nodes) => nodes.map((node) => node.getAttribute("data-product-navigation-item"))),
    reachableDestinations)
  assert.equal(await nav.getAttribute("aria-label"), shellCopy.navigation)
  assert.equal(await logout.innerText(), shellCopy.logout)
  assert.equal(await page.evaluate(() => document.documentElement.lang), DOMAINRY_ACCEPTED_DEFAULT_LOCALE)

  const geometry = await page.evaluate(() => {
    const root = document.documentElement
    const frame = document.querySelector(".app-frame").getBoundingClientRect()
    const shell = document.querySelector(".product-shell").getBoundingClientRect()
    const header = document.querySelector(".app-header").getBoundingClientRect()
    const side = document.querySelector("[data-product-navigation]")
    return {
      width: innerWidth, height: innerHeight, documentWidth: root.clientWidth, scrollWidth: root.scrollWidth,
      frameLeft: frame.left, frameRight: frame.right, shellLeft: shell.left, shellRight: shell.right,
      headerLeft: header.left, headerRight: header.right, sidebarLeft: side.getBoundingClientRect().left,
      sidebarPosition: getComputedStyle(side).position,
    }
  })
  const closeEnough = (a, b) => assert.ok(Math.abs(a - b) <= 1, `Expected ${a} to align with ${b}`)
  assert.equal(geometry.width, viewport.width)
  assert.equal(geometry.height, viewport.height)
  assert.equal(geometry.scrollWidth, geometry.documentWidth)
  for (const edge of [geometry.frameLeft, geometry.shellLeft, geometry.headerLeft]) closeEnough(edge, 0)
  for (const edge of [geometry.frameRight, geometry.shellRight, geometry.headerRight]) closeEnough(edge, geometry.documentWidth)
  if (!narrow) {
    await toggle.waitFor({ state: "hidden" })
    assert.equal(geometry.sidebarPosition, "sticky")
    closeEnough(geometry.sidebarLeft, 0)
  }

  async function current(id) {
    const link = nav.locator('[data-product-navigation-item][aria-current="page"]')
    await link.and(nav.locator(`[data-product-navigation-item="${id}"]`)).waitFor({ state: narrow ? "attached" : "visible" })
    assert.equal(await link.count(), 1)
    if (!narrow || await nav.isVisible()) assert.equal(await link.filter({ visible: true }).count(), 1)
  }

  async function openNavigation() {
    await toggle.click()
    await nav.waitFor()
    assert.equal(await toggle.getAttribute("aria-expanded"), "true")
    await page.waitForFunction(() => document.activeElement?.matches('[data-product-navigation-item][aria-current="page"]'))
    const bounds = await page.evaluate(() => {
      const header = document.querySelector(".app-header").getBoundingClientRect()
      const nav = document.querySelector("[data-product-navigation]")
      const box = nav.getBoundingClientRect()
      const backdrop = document.querySelector(".navigation-backdrop").getBoundingClientRect()
      const logout = document.querySelector('[data-product-session-control="logout"]')
      const button = logout.getBoundingClientRect()
      return {
        left: box.left, right: box.right, top: box.top, bottom: box.bottom, overlayBottom: backdrop.bottom,
        headerBottom: header.bottom, width: innerWidth, height: innerHeight, position: getComputedStyle(nav).position,
        backgroundInert: document.querySelector("#overview").inert,
        scrollLocked: getComputedStyle(document.documentElement).overflowY === "hidden",
        sessionReachable: logout.contains(document.elementFromPoint(button.x + button.width / 2, button.y + button.height / 2)),
      }
    })
    closeEnough(bounds.left, 0)
    closeEnough(bounds.right, bounds.width)
    closeEnough(bounds.top, bounds.headerBottom)
    closeEnough(bounds.overlayBottom, bounds.height)
    assert.ok(bounds.bottom <= bounds.height)
    assert.equal(bounds.position, "fixed")
    assert.ok(bounds.sessionReachable && bounds.backgroundInert && bounds.scrollLocked)
  }

  async function assertDismissal(focusReturns) {
    await nav.waitFor({ state: "hidden" })
    await overlay.waitFor({ state: "detached" })
    assert.equal(await toggle.getAttribute("aria-expanded"), "false")
    assert.ok(await page.evaluate(() =>
      !document.querySelector("#overview").inert && getComputedStyle(document.documentElement).overflowY !== "hidden"))
    if (focusReturns) assert.ok(await toggle.evaluate((element) => document.activeElement === element))
  }

  await current("overview")
  const dismissals = []
  if (narrow) {
    await openNavigation()
    if (measureMobileControls) await measure(page, "窄屏导航")
    await page.keyboard.press("Escape")
    await assertDismissal(true)
    dismissals.push("escape")

    await openNavigation()
    await overlay.click({ position: { x: 8, y: viewport.height - 80 } })
    await assertDismissal(true)
    dismissals.push("backdrop")

    await openNavigation()
    await toggle.click()
    await assertDismissal(true)
    dismissals.push("trigger")

    await openNavigation()
    await page.setViewportSize({ width: 960, height: viewport.height })
    await overlay.waitFor({ state: "detached" })
    await page.setViewportSize(viewport)
    await assertDismissal(false)
    dismissals.push("resize")
  }

  const routeHeadings = []
  for (const id of [...reachableDestinations.slice(1), "overview"]) {
    if (narrow) await openNavigation()
    const link = nav.locator(`[data-product-navigation-item="${id}"]`)
    assert.equal(await link.getAttribute("data-product-navigation-kind"), "task")
    assert.equal(await link.innerText(), shellCopy[id])
    const [primary, secondary] = await nav.evaluate(node => [":scope > a span", "#directory-menu a span"].map(selector =>
      Array.from(node.querySelectorAll(selector), span => span.getBoundingClientRect().left)))
    for (const column of [primary, secondary]) for (const left of column) closeEnough(left, column[0])
    if (secondary.length) assert.ok(secondary[0] > primary[0])
    await link.click()
    await page.waitForFunction((destination) => location.hash === `#${destination}` && document.activeElement?.id === destination, id)
    await current(id)
    if (narrow) await assertDismissal(false)
    const heading = narrow && id === "overview" ? page.locator(".app-header strong") : page.locator(`#${id}`).getByRole("heading", { name: shellCopy[id], exact: true })
    assert.ok(await heading.isVisible())
    const positioned = await heading.evaluate((element) => {
      const bounds = element.getBoundingClientRect()
      return !!element.closest(".app-header") || bounds.top >= document.querySelector(".app-header").getBoundingClientRect().bottom - 1
        && bounds.bottom <= innerHeight
    })
    assert.ok(positioned, `Destination heading ${id} is clipped at width ${viewport.width}`)
    routeHeadings.push(id)
  }
  await page.evaluate(() => { location.hash = "#unavailable-workspace-section" })
  await current("overview")
  await page.evaluate(() => { window.scrollTo(0, 120) })
  assert.ok(await page.evaluate(() => document.documentElement.scrollHeight <= innerHeight || window.scrollY > 0))
  await page.evaluate(() => window.scrollTo(0, 0))

  shells.push({ viewport, geometry, reachableDestinations, headings: routeHeadings, dismissals,
    defaultLocale: DOMAINRY_ACCEPTED_DEFAULT_LOCALE, browserLocale: "en-US", shellCopyKeys: shellMessageKeys.length })
}

async function verifyWorkspace(viewport, shellOnly = false) {
  const context = await browser.newContext({ viewport, locale: "en-US", permissions: ["microphone"] })
  try {
    assert.deepEqual(await context.storageState(), { cookies: [], origins: [] })
    const page = await context.newPage()
    page.setDefaultTimeout(12000)
    await page.goto(origin + "/#overview")
    await page.getByRole("heading", { name: shellCopy.loginTitle, exact: true }).waitFor()
    await page.getByText(shellCopy.loginDescription, { exact: true }).waitFor()
    assert.deepEqual(await page.evaluate(() => [navigator.language, document.documentElement.lang]), ["en-US", DOMAINRY_ACCEPTED_DEFAULT_LOCALE])
    if (!shellOnly) {
      await button(page, shellCopy.login).waitFor()
      await measure(page, "登录")
    }
    const { permissions } = await signInEnterprise(page, credential)
    assert.ok(Array.isArray(permissions))
    await page.getByText("服务已连接").waitFor()
    if (!shellOnly) await button(page, "新建录音").waitFor()
    await verifyShell(page, viewport, permissions, !shellOnly)
    if (shellOnly) {
      await page.goto(`${origin}/?shell-entry#voiceprints`)
      await page.getByText("服务已连接").waitFor()
      await page.waitForFunction(() => {
        const heading = document.querySelector("#voiceprint-library-title")
        const header = document.querySelector(".app-header")
        if (!heading || !header) return false
        const bounds = heading.getBoundingClientRect()
        return bounds.top >= header.getBoundingClientRect().bottom - 1 && bounds.bottom <= innerHeight
      })
      assert.equal(await page.locator('[data-product-navigation-item][aria-current="page"]').getAttribute("data-product-navigation-item"),
        "voiceprints")
      await page.waitForLoadState("networkidle")
      shells.at(-1).deepLinkReachedSection = true
      return
    }
    await measure(page, "录音工作台")

    assert.equal(await button(page, "选择录音场合").count(), 0)

    await page.evaluate(() => { location.hash = "occasions" })
    const directory = page.locator(".directory-workspace")
    const occasions = await openPicker(page, "选择场合")
    if (emptyDirectory) {
      await measure(page, "目前没有场合")
      await button(directory, "选择场合").click()
    } else {
      await occasions.getByRole("listitem").first().getByRole("button").click()
      await openPicker(page, "添加参与人")
      await measure(page, "场合详情与参与人选项")
      await button(directory, "添加参与人").click()
    }
    await button(directory, "新建场合").click()
    const newOccasion = directory.getByRole("form", { name: "新建场合" })
    const scenePicker = await openPicker(page, "选择场景")
    await measure(page, "新建场合和场景选项")
    await measureLongPickerValue(page, scenePicker, newOccasion, "新建场合已选择长场景名称", 120)
    await button(newOccasion, "取消").click()
    for (const name of ["场景", "联系人"]) {
      if (viewport.width < 768) await button(page, shellCopy.navigationToggle).click()
      await page.getByRole("link", { name, exact: true }).click()
      await button(directory, `新建${name}`).click()
      const form = directory.getByRole("form", { name: `新建${name}` })
      await measure(page, `新建${name}`)
      await button(form, "取消").click()
    }
    const contacts = await openPicker(page, "选择联系人")
    if (emptyDirectory) {
      await measure(page, "目前没有联系人")
      await button(directory, "选择联系人").click()
    } else {
      await contacts.getByRole("listitem").first().getByRole("button").click()
      await button(directory, "编辑联系人").waitFor()
      await measure(page, "联系人详情")
    }
    await page.evaluate(() => { location.hash = "voiceprints" })
    const library = page.getByRole("region", { name: "声纹库", exact: true })
    await openPicker(page, "按场景筛选")
    await measure(page, "声纹库场景筛选")
    await button(library, "按场景筛选").click()
    const expand = button(library, "同场已确认发言人")
    if (await expand.count()) {
      await expand.first().click()
      await library.getByRole("region", { name: "声纹来源场合已确认发言人" }).waitFor()
      await measure(page, "声纹来源发言人")
      await expand.first().click()
    }

    await page.evaluate(() => { location.hash = "overview" })
    const archive = page.getByRole("region", { name: "我的录音" })
    let playback = button(archive.getByRole("listitem").filter({ hasText: "已转录" }).first(), /^打开回放：/)
    if (process.env.RECORDER_RUNTIME_TRANSCRIPT_TITLE) {
      playback = button(archive, "打开回放：" + process.env.RECORDER_RUNTIME_TRANSCRIPT_TITLE)
    }
    await playback.click()
    const transcript = page.getByRole("region", { name: "录音转录" })
    await button(transcript, "转录").click()
    const more = button(transcript, /^更多操作 /).first()
    await more.waitFor()
    await measure(page, "录音回放与转录")
    const info = button(page, "录音信息与管理")
    await info.click()
    const deletion = button(page, "删除录音")
    if (await deletion.count()) {
      await deletion.click()
      const confirmDeletion = page.getByRole("region", { name: "确认删除录音" })
      await measure(page, "确认删除录音")
      await button(confirmDeletion, "取消").click()
    }
    await info.click()
    for (const [control, name] of [
      [/^标注/, "标注说话人"],
      [/^修正文案 /, "修正转录文案"],
      [/^调整说话人 /, "调整片段说话人"],
      [/^分段调整 /, "分段调整"],
      [/^添加笔记草稿 /, "添加笔记草稿"],
    ]) {
      if (name === "标注说话人") {
        await button(transcript, control).first().click()
      } else {
        await more.click()
        await page.getByRole("menuitem", { name: control }).click()
      }
      const form = transcript.getByRole("form", { name, exact: true })
      await form.waitFor()
      await measure(page, name)
      if (name === "标注说话人") {
        await assertConsentFits(form.getByRole("checkbox", { name: "我已取得此人的声纹登记授权" }))
        const contactPicker = await openPicker(form, "选择已有联系人")
        await measureLongPickerValue(page, contactPicker, form, "标注说话人已选择长联系人名称", 120)
      }
      await button(form, "取消").click()
    }
    await more.click()
    const memory = page.getByRole("menuitem", { name: /^添加记忆 / })
    if (await memory.count()) {
      await memory.first().click()
      const memoryForm = transcript.getByRole("form", { name: /^为 .+ 添加记忆$/ })
      await memoryForm.waitFor()
      await assertConsentFits(memoryForm.getByRole("checkbox"))
      await measure(page, "添加人物记忆")
      await button(memoryForm, "取消").click()
    } else {
      await page.keyboard.press("Escape")
    }
    await info.click()
    const ranges = page.getByRole("region", { name: "片段标签" })
    await button(ranges, "添加片段标签").click()
    const rangePicker = await openPicker(page, "选择片段标签")
    await measure(page, "添加录音片段标签")
    await measureLongPickerValue(page, rangePicker, ranges, "录音区间已选择长标签名称", 160)
    await button(ranges, "取消").click()
    await info.click()
    await button(transcript, "录音摘要").click()
    const generate = button(page.getByRole("region", { name: "录音摘要" }), /^(重新)?生成 AI 草稿$/)
    if (await generate.count()) {
      await generate.click()
      const confirmation = page.getByRole("region", { name: "确认模型生成" })
      await measure(page, "确认生成 AI 草稿")
      await button(confirmation, "取消").click()
    }
    await button(page, "新建录音").click()
    const captureConsent = page.getByRole("checkbox", { name: "我已告知参与者并取得同意" })
    await assertConsentFits(captureConsent)
    const preview = page.getByRole("checkbox", { name: "录制中预览转录" })
    await assertConsentFits(preview)
    assert.equal(await preview.isChecked(), true)
    assert.equal(await captureConsent.isChecked(), true)
    await button(page, "开始录音").click()
    await button(page, "暂停录音").waitFor()
    await page.getByRole("region", {name:"转录预览", exact:true}).getByText(/满 30 秒/).waitFor()
    await measure(page, "正在录音并等待首段预览")
    await button(page, "暂停录音").click()
    await button(page, "继续录音").waitFor()
    await measure(page, "录音暂停")
  } finally {
    await context.close()
  }
}

async function verifyLimitedWorkspace() {
  if (!limitedCredentialPath) return undefined
  const limited = JSON.parse(await readFile(limitedCredentialPath, "utf8"))
  const context = await browser.newContext({ viewport: viewports[0], locale: "en-US" })
  try {
    const page = await context.newPage()
    await page.goto(`${origin}/#voiceprints`)
    const session = await signInEnterprise(page, limited)
    assert.ok(["scene.read", "occasion.read", "contact.read"].every((permission) => !session.permissions.includes(permission)))
    await page.getByText("服务已连接").waitFor()
    const current = page.locator('[data-product-navigation-item][aria-current="page"]')
    assert.equal(await current.getAttribute("data-product-navigation-item"), "overview")
    const hasDevices = session.permissions.includes("recording.save_audio")
    assert.equal(await page.locator("[data-product-navigation-item]").count(), hasDevices ? 2 : 1)
    assert.equal(await page.locator("#voiceprints, #occasions").count(), 0)
    assert.equal(await page.locator("#devices").count(), hasDevices ? 1 : 0)
    const denied = []
    for (const route of ["/api/occasions", "/api/scenes", "/api/contacts", "/api/voiceprints"]) {
      const response = await page.request.get(origin + route, { headers: {
        Authorization: `Bearer ${session.access_token}`, "X-Tenant-ID": session.tenant_id,
        "X-Domainry-Product-Surface": "business_workspace",
      } })
      assert.equal(response.status(), 403, route)
      denied.push(route)
    }
    return { denied, current: "overview", hiddenDestinations: ["occasions", "voiceprints"] }
  } finally {
    await context.close()
  }
}

try {
  for (const viewport of viewports) await verifyWorkspace(viewport, shellOnly)
  await verifyWorkspace({ width: 320, height: 560 }, true)
  const limitedActor = await verifyLimitedWorkspace()
  const failures = states.filter(({ state, controls, violations, overflow_px, pairs }) => {
    if (violations.length || overflow_px) return true
    // A single SSO button has no pair to measure. All workbench states must have pairs.
    if (state === "登录") return controls !== 1
    return pairs === 0
  })
  const report = { emptyDirectory, minimum_required_px: DOMAINRY_MIN_CONTROL_GAP_PX, ...(shellOnly ? {} : { controlSpacingVerified: failures.length === 0 }),
    shellContracts: [DOMAINRY_NAVIGATION_SEMANTICS_CONTRACT, DOMAINRY_SHELL_GEOMETRY_CONTRACT, DOMAINRY_LOCALE_STATE_CONTRACT,
      DOMAINRY_LOCALE_CATALOG_CONTRACT, DOMAINRY_RESPONSIVE_SHELL_CONTRACT], shells, limitedActor,
    states: states.map(({ violations: _violations, ...summary }) => summary), failures }
  if (process.env.DOMAINRY_CONTROL_SPACING_REPORT) {
    await writeFile(process.env.DOMAINRY_CONTROL_SPACING_REPORT, JSON.stringify(report, null, 2) + "\n")
  }
  if (shellOnly) console.log(`Verified browser navigation across ${shells.length} viewport sizes.`)
  else {
    assert.ok(report.controlSpacingVerified, JSON.stringify(failures, null, 2))
    console.log(`Verified browser control spacing in ${states.length} states across ${viewports.length} viewport sizes.`)
  }
} finally {
  await browser.close()
}
