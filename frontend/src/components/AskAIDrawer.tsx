import { useEffect, useState, type FormEvent } from "react"
import { Bot, Play, Send, Sparkles, X } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { formatDuration } from "@/lib/time"
import { workClient, type AssistantAskResponse } from "@/work-client"

const QUICK_PROMPTS = [
  "我有哪些待办被阻塞了？",
  "日本客户价格底线是多少？",
  "最近承诺过谁什么事？",
]

export function AskAIDrawer({
  open,
  onClose,
  onOpenRecording,
}: {
  open: boolean
  onClose: () => void
  onOpenRecording: (recordingID: string, startMS?: number) => void
}) {
  const [question, setQuestion] = useState("")
  const [asking, setAsking] = useState(false)
  const [error, setError] = useState("")
  const [history, setHistory] = useState<AssistantAskResponse[]>([])

  useEffect(() => {
    function onKeyDown(event: KeyboardEvent) {
      if (event.key === "Escape" && open) onClose()
    }
    document.addEventListener("keydown", onKeyDown)
    return () => document.removeEventListener("keydown", onKeyDown)
  }, [open, onClose])

  if (!open) return null

  async function ask(raw: string) {
    const trimmed = raw.trim()
    if (!trimmed || asking) return
    setAsking(true)
    setError("")
    try {
      const response = await workClient.askAssistant({ question: trimmed })
      setHistory((prev) => [response, ...prev].slice(0, 12))
      setQuestion("")
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "追问失败，请稍后重试。")
    } finally {
      setAsking(false)
    }
  }

  function handleSubmit(event: FormEvent) {
    event.preventDefault()
    void ask(question)
  }

  return (
    <div className="fixed inset-0 z-50 flex justify-end bg-foreground/20 backdrop-blur-[2px]" role="dialog" aria-modal="true" aria-label="Ask AI 跨源追问">
      <div className="fixed inset-0" onClick={onClose} aria-hidden="true" />
      <aside className="relative z-10 flex h-full w-full max-w-[480px] flex-col border-l border-border bg-card shadow-2xl">
        <header className="flex items-center justify-between gap-3 border-b border-border px-5 py-4">
          <div className="flex items-center gap-2.5">
            <span className="inline-flex size-8 items-center justify-center rounded-lg bg-primary/10 text-primary">
              <Bot className="size-4" aria-hidden="true" />
            </span>
            <div>
              <h2 className="text-sm font-bold text-foreground">Ask AI · 跨源追问</h2>
              <p className="text-xs text-muted-foreground">检索录音原声、人物记忆、外部动态与个人待办</p>
            </div>
          </div>
          <Button type="button" variant="ghost" size="icon" aria-label="关闭 Ask AI" onClick={onClose}>
            <X className="size-4" />
          </Button>
        </header>

        <div className="flex-1 overflow-y-auto px-5 py-4">
          {history.length === 0 ? (
            <div className="grid gap-4 py-8 text-center">
              <span className="mx-auto inline-flex size-11 items-center justify-center rounded-2xl bg-primary/10 text-primary">
                <Sparkles className="size-5" aria-hidden="true" />
              </span>
              <div className="grid gap-1">
                <p className="text-sm font-semibold text-foreground">随时追问任何录音、人物或进度</p>
                <p className="text-xs text-muted-foreground">回答严格基于真实记录，点击时间戳直接跳转回听原声。</p>
              </div>
              <div className="mt-2 flex flex-wrap justify-center gap-2">
                {QUICK_PROMPTS.map((prompt) => (
                  <button
                    key={prompt}
                    type="button"
                    className="prompt-suggestion"
                    disabled={asking}
                    onClick={() => void ask(prompt)}
                  >
                    {prompt}
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <div className="grid gap-4">
              {history.map((item, idx) => (
                <article key={`${item.question}-${idx}`} className="grid gap-2.5 rounded-xl border border-border bg-secondary/25 p-4">
                  <div className="flex items-center justify-between gap-2">
                    <p className="text-sm font-semibold text-foreground">{item.question}</p>
                    <Badge variant="outline" className="shrink-0 rounded-full text-[11px]">
                      {item.citations.length === 0 ? "暂无匹配" : item.answer_source === "llm" ? "LLM 推理" : "权威检索"}
                    </Badge>
                  </div>
                  <p className="whitespace-pre-line text-sm leading-6 text-foreground/90">{item.answer}</p>
                  {item.citations.length > 0 && (
                    <div className="flex flex-wrap gap-1.5 pt-1">
                      {item.citations.slice(0, 5).map((cite) => {
                        const canJump = Boolean(cite.recording_id)
                        return (
                          <button
                            key={`${cite.kind}-${cite.id}`}
                            type="button"
                            disabled={!canJump}
                            onClick={() => {
                              if (cite.recording_id) {
                                onOpenRecording(cite.recording_id, cite.start_ms)
                                onClose()
                              }
                            }}
                            className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-border bg-card px-2.5 py-1.5 text-left text-xs text-foreground transition-colors hover:border-primary/40 hover:bg-primary/5 disabled:cursor-default disabled:opacity-75"
                          >
                            {cite.start_ms && cite.start_ms > 0 ? (
                              <span className="inline-flex shrink-0 items-center gap-1 font-mono font-semibold text-primary">
                                <Play className="size-3" aria-hidden="true" />
                                {formatDuration(cite.start_ms, true)}
                              </span>
                            ) : null}
                            <span className="truncate font-medium">{cite.title}</span>
                          </button>
                        )
                      })}
                    </div>
                  )}
                </article>
              ))}
            </div>
          )}
        </div>

        <footer className="border-t border-border bg-card px-5 py-3.5">
          {error && <p className="mb-2 text-xs text-destructive" role="alert">{error}</p>}
          <form className="flex items-center gap-2" onSubmit={handleSubmit}>
            <Input
              className="h-10 flex-1 rounded-[10px]"
              placeholder="输入问题，例如：日本客户价格底线是多少？"
              value={question}
              disabled={asking}
              onChange={(event) => setQuestion(event.target.value)}
            />
            <Button type="submit" disabled={asking || !question.trim()} className="h-10 gap-1.5 rounded-[10px] px-4">
              <Send className="size-3.5" aria-hidden="true" />
              <span>{asking ? "检索中" : "追问"}</span>
            </Button>
          </form>
        </footer>
      </aside>
    </div>
  )
}
