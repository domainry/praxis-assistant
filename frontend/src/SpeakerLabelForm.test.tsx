import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react"
import { afterEach, expect, it, vi } from "vitest"
import { SpeakerLabelForm } from "./SpeakerLabelForm"
import { projectClient, type TranscriptSegment, type VoiceprintPage } from "./project-client"

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

const active: VoiceprintPage = {
  authorized_at: 1796942400123, consent_epoch: 1, page: 1, items: [], has_next: false, can_purge: false, can_revoke: true,
}
const revoked = { ...active, authorized_at: undefined, consent_epoch: 2, can_revoke: false }
const target = { segment_id: "seg", expected_speaker: "1", expected_revision: 0 }

function open(existing = true) {
  const submit = vi.spyOn(projectClient, "labelSpeaker").mockResolvedValue({ id: "label" })
  const segment: TranscriptSegment = { id: "seg", start_ms: 0, end_ms: 4100, text: "周一", speaker_local_id: "1",
    assignment_revision: 0, ...(existing ? { contact_id: "a", contact_name: "阿文" } : {}) }
  render(<SpeakerLabelForm recording="recording" segment={segment} revision={0} close={vi.fn()} saved={vi.fn()} reload={vi.fn()} />)
  return submit
}

function save() {
  fireEvent.click(screen.getByRole("button", { name: "保存标注" }))
}

it("saves just the identity when consent already exists", async () => {
  vi.spyOn(projectClient, "contactVoiceConsent").mockResolvedValue(active)
  const submit = open()
  expect(await screen.findByText(/声纹已授权/)).toBeVisible()
  expect(screen.queryByRole("checkbox")).toBeNull()
  save()
  await waitFor(() => expect(submit).toHaveBeenCalledWith("recording", { ...target, contact_id: "a" }, expect.any(String)))
})

it("offers the checked grant again after revocation and honors an opt-out", async () => {
  vi.spyOn(projectClient, "contactVoiceConsent").mockResolvedValueOnce(active).mockResolvedValue(revoked)
  const submit = open()
  await screen.findByText(/声纹已授权/)
  fireEvent(document, new Event("visibilitychange"))
  const grant = await screen.findByRole("checkbox")
  expect(grant).toBeChecked()
  fireEvent.click(grant)
  save()
  await waitFor(() => expect(submit.mock.calls[0][1]).toEqual({ ...target, contact_id: "a" }))
})

it("retains labeling on an unavailable consent check without sending a grant", async () => {
  vi.spyOn(projectClient, "contactVoiceConsent").mockRejectedValue(new Error("offline"))
  const submit = open()
  expect(await screen.findByRole("alert")).toHaveTextContent("仍可保存人物标注")
  expect(screen.queryByRole("checkbox")).toBeNull()
  save()
  await waitFor(() => expect(submit.mock.calls[0][1]).toEqual({ ...target, contact_id: "a" }))
})

it("defaults a new contact to checked and ignores the old reply", async () => {
  let finish!: (value: VoiceprintPage) => void
  const pending = new Promise<VoiceprintPage>((resolve) => { finish = resolve })
  const read = vi.spyOn(projectClient, "contactVoiceConsent").mockReturnValueOnce(pending).mockResolvedValue(revoked)
  vi.spyOn(projectClient, "directory").mockResolvedValue({ items: [{ id: "b", name: "小张" }], has_next: false, page: 1 })
  const submit = open()
  fireEvent.click(screen.getByRole("button", { name: "清除选择" }))
  fireEvent.click(screen.getByRole("checkbox"))
  fireEvent.click(screen.getByRole("button", { name: "选择已有联系人" }))
  fireEvent.click(await screen.findByRole("button", { name: "小张" }))
  expect(await screen.findByRole("checkbox")).toBeChecked()
  await act(async () => finish(active))
  expect(read.mock.calls[0][1].aborted).toBe(true)
  expect(screen.queryByText(/声纹已授权/)).toBeNull()
  save()
  await waitFor(() => expect(submit.mock.calls[0][1]).toEqual({ ...target, contact_id: "b", grant_voiceprint: true }))
})

it("preserves an opt-out while typing a new name", async () => {
  const read = vi.spyOn(projectClient, "contactVoiceConsent").mockResolvedValue(revoked)
  const submit = open(false)
  const name = screen.getByLabelText("新联系人姓名")
  fireEvent.change(name, { target: { value: "小张" } })
  fireEvent.click(screen.getByRole("checkbox"))
  fireEvent.change(name, { target: { value: "小林" } })
  expect(screen.getByRole("checkbox")).not.toBeChecked()
  save()
  await waitFor(() => expect(submit.mock.calls[0][1]).toEqual({ ...target, contact_name: "小林" }))
  expect(read).not.toHaveBeenCalled()
})
