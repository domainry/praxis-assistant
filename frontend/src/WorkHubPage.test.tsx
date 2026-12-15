import { render, screen, waitFor } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { WorkHubPage } from "./pages/WorkHubPage"
import { workClient } from "./work-client"

describe("WorkHubPage cross-recording Ask AI", () => {
  beforeEach(() => {
    vi.restoreAllMocks()
    vi.spyOn(workClient, "listTodos").mockResolvedValue({ items: [], total: 0, limit: 6, offset: 0 })
    vi.spyOn(workClient, "listContexts").mockResolvedValue({ items: [], total: 0, limit: 6, offset: 0 })
  })

  it("submits cross-recording question and jumps to recording on timestamp citation click", async () => {
    vi.spyOn(workClient, "askAssistant").mockResolvedValue({
      question: "日本客户价格底线",
      answer: "已检索到 1 条录音原声：[日本客户报价沟通 · 04:12] 价格底线是每席位 120 美元",
      citations: [
        {
          kind: "transcript",
          id: "seg-1",
          title: "日本客户报价沟通",
          excerpt: "价格底线是每席位 120 美元",
          recording_id: "rec-jp-1",
          segment_id: "seg-1",
          start_ms: 252000,
        },
      ],
      matched_counts: { transcripts: 1, summaries: 0, memories: 0, todos: 0, contexts: 0 },
    })
    const onOpenRecording = vi.fn()
    const user = userEvent.setup()

    render(<WorkHubPage locale="zh-CN" onNavigate={() => {}} onOpenRecording={onOpenRecording} />)

    const input = await screen.findByPlaceholderText(/问任何事/)
    await user.type(input, "日本客户价格底线")
    await user.click(screen.getByRole("button", { name: "追问" }))

    await waitFor(() => expect(screen.getByText(/已检索到 1 条录音原声/)).toBeVisible())
    const jumpButton = screen.getByRole("button", { name: /00:04:12.*日本客户报价沟通/ })
    await user.click(jumpButton)
    expect(onOpenRecording).toHaveBeenCalledWith("rec-jp-1", 252000)
  })
})
