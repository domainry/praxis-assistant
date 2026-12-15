import assert from "node:assert/strict"

export function observePreview(page, reportPath) {
  const replies = new Map()
  const outcomes = []
  const metrics = { outcomes, layouts: [] }
  page.on("response", response => {
    if (!/\/recording-captures\/[^/]+\/preview$/.test(response.url())) return
    const block = response.request().postDataJSON().block
    outcomes.push({ block, status: response.status() })
    void response.json().then(result => {
      if (response.ok() && result.block === block) replies.set(block, result.items)
    }).catch(() => {})
  })
  async function layout(selector, name) {
    for (const width of [390, 1280]) {
      await page.setViewportSize({ width, height: 840 })
      await page.locator(selector).first().evaluate(node => window.scrollTo(0, window.scrollY + node.getBoundingClientRect().top - 80))
      const size = await page.locator(selector).first().evaluate(node => ({
        view: innerWidth, document: document.documentElement.scrollWidth, inside: node.scrollWidth, available: node.clientWidth,
      }))
      metrics.layouts.push({ name, ...size })
      await page.locator(selector).first().screenshot({ path: reportPath + "." + name + "-" + width + ".png" })
    }
  }
  return {
    metrics,
    async enable() {
      const toggle = page.getByLabel("录制中预览转录")
      assert.equal(await toggle.isChecked(), true)
    },
    async offline() {
      await page.getByText(/已离线，录音继续保存在本机/).waitFor({ timeout: 5000 })
      metrics.offlineNotice = true
    },
    async live() {
      metrics.liveRows = await page.locator(".capture-surface .capture-preview li").count()
      await layout(".capture-surface", "live")
    },
    async processing() {
      metrics.waitingRows = await page.locator(".recording-transcript .capture-preview li").count()
      metrics.finalBeforeSuccess = await page.locator(".recording-transcript .transcript-segments > li").count()
    },
    async final(finalized, label, read) {
      const rows = page.locator(".recording-transcript .transcript-segments > li")
      await rows.first().waitFor({ timeout: 25_000 })
      assert.equal(await rows.count(), finalized.items.length)
      assert.equal(await page.locator(".capture-preview").count(), 0)
      metrics.finalCount = finalized.items.length
      metrics.replaced = true
      assert.ok(metrics.liveRows > 0 && metrics.waitingRows > 0 && metrics.finalBeforeSuccess === 0)
      assert.deepEqual(outcomes.slice(0, 2), [{block: 0,status: 200},{block: 1,status: 200}])
      metrics.blocks = [...replies].map(([block, items]) => ({ block, turns: items.length, speakers: new Set(items.map(t => t.temporary_id)).size }))
      const turns = [...replies.values()].flat()
      assert.ok(turns.length > 0)
      for (const {start_ms, end_ms, temporary_id} of turns) {
        assert.ok(temporary_id?.startsWith(1 + Math.floor(start_ms / 30_000) + "-"))
        assert.ok(end_ms > start_ms)
      }
      for (const item of finalized.items) {
        const expected = turns.filter(t => t.start_ms < item.end_ms && t.end_ms > item.start_ms).map(t => ({
          start_ms: t.start_ms, end_ms: t.end_ms, temporary_id: t.temporary_id,
          bounds_changed: t.start_ms !== item.start_ms || t.end_ms !== item.end_ms,
          text_changed: t.text !== item.text,
        }))
        assert.deepEqual(item.preview ?? [], expected)
      }
      const refs = finalized.items.flatMap(row => row.preview ?? [])
      metrics.references = refs.length
      metrics.changedText = refs.filter(row => row.text_changed).length
      metrics.changedTiming = refs.filter(row => row.bounds_changed).length
      metrics.merged = finalized.items.filter(row => row.preview?.length > 1).length
      const pos = finalized.items.findIndex(row => row.speaker_local_id && row.preview?.length && !row.contact_id)
      assert.ok(pos >= 0)
      const row = rows.nth(pos)
      await row.getByRole("button", {name:"查看预览记录"}).click()
      const link = row.getByRole("button", {name:/回听预览位置/}).first()
      await link.click()
      const seekTo = finalized.items[pos].preview[0].start_ms
      await page.waitForFunction(ms => Math.abs(document.querySelector(".recording-playback audio").currentTime * 1000 - ms) < 150, seekTo)
      metrics.seekMS = seekTo
      await layout(".capture-changes:has([aria-expanded=true])","history")
      await row.getByRole("button", {name:/^标注说话人/}).first().click()
      const form = page.getByRole("form", {name:"标注说话人"})
      await form.getByLabel("新联系人姓名").fill(label)
      await form.getByLabel("我已取得此人的声纹登记授权").uncheck()
      await form.getByRole("button", {name:"保存标注"}).click()
      await row.locator(".transcript-speaker").getByText(label, {exact:true}).waitFor()
      const reloaded = await read()
      const updated = reloaded.items.find(item => item.id === finalized.items[pos].id)
      assert.equal(updated.contact_name,label)
      assert.deepEqual(updated.preview,finalized.items[pos].preview)
      metrics.relabelled = true
      if (await row.getByRole("button", {name:"查看预览记录"}).count()) await row.getByRole("button", {name:"查看预览记录"}).click()
      await row.locator(".capture-changes").getByText(new RegExp(label)).waitFor()
      assert.equal(await rows.count(),finalized.items.length)
      metrics.labelVisible = true
      await row.locator(".capture-changes").screenshot({path:reportPath + ".labeled.png"})
      assert.ok(metrics.layouts.every(x => x.document <= x.view && x.inside <= x.available))
    },
  }
}
