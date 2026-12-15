import assert from "node:assert/strict"
import { chromium } from "playwright-core"

export async function signInEnterprise(page, credential) {
  const origin = new URL(page.url()).origin
  await page.getByRole("button", { name: "使用公司账号单点登录" }).click()
  await page.waitForURL(url => url.pathname === "/auth/authorize")
  const authorization = new URL(page.url())
  assert.equal(authorization.origin, process.env.RECORDER_TEST_ISSUER || "http://127.0.0.1:8081")
  assert.equal(authorization.searchParams.get("client_id"), "verdent-recorder")
  assert.equal(authorization.searchParams.get("redirect_uri"), origin + "/auth/callback")
  assert.equal(authorization.searchParams.get("code_challenge_method"), "S256")
  await page.getByRole("button", { name: "使用用户名密码登录", exact: true }).click()
  await page.getByLabel("登录账号", { exact: true }).fill(credential.login_id)
  await page.locator('input[type="password"]').fill(credential.initial_password)
  const [response] = await Promise.all([
    page.waitForResponse(response => response.url() === origin + "/auth/code/exchange"),
    page.getByRole("button", { name: "登录企业控制台", exact: true }).click(),
  ])
  assert.equal(response.status(), 200)
  const session = await response.json()
  assert.ok(session.access_token && session.tenant_id && !session.refresh_token)
  await page.getByText("服务已连接", { exact: true }).waitFor()
  await page.waitForLoadState("networkidle")
  return session
}

export async function browserSession(origin, credential) {
  const executablePath = process.env.DOMAINRY_BROWSER_EXECUTABLE
  const browser = await chromium.launch(executablePath ? { executablePath } : { channel: "chrome" })
  try {
    const page = await browser.newPage()
    await page.goto(origin)
    const session = await signInEnterprise(page, credential)
    const cookies = (await page.context().cookies(origin + "/auth/refresh")).filter(c => c.httpOnly)
    assert.ok(cookies.length)
    return { session, cookies }
  } finally {
    await browser.close()
  }
}
