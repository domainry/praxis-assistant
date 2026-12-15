import { useEffect, useRef, useState } from "react"
import { ChevronDown, Sparkles } from "lucide-react"
import { Button } from "@/components/ui/button"
import { useDirectoryCommand } from "./DirectoryPicker"
import { projectClient, type NoteGenerationState } from "./project-client"

const formats = [
  { id: "general", label: "自动提炼", hint: "根据录音整理要点，有明确决定或待办时一并列出。" },
  { id: "memo", label: "个人备忘", hint: "记录想法、灵感和准备做的事。" },
  { id: "conversation", label: "访谈记录", hint: "按问题整理受访者的观点、经历和例子。" },
  { id: "lecture", label: "学习笔记", hint: "按主题整理知识点、方法、步骤和实例。" },
  { id: "minutes", label: "会议纪要", hint: "梳理议题、结论、未决问题和行动分工。" },
  { id: "sales", label: "客户拜访", hint: "记录客户需求、交付承诺、顾虑和后续跟进。" },
  { id: "one_on_one", label: "一对一沟通", hint: "整理目标进展、所需支持和双方反馈。" },
  { id: "interview", label: "面试评估", hint: "根据原话梳理候选人的能力、亮点和顾虑。" },
]

export function NoteGeneration({ recording, completed }: { recording: string; completed: () => void }) {
  const [selection, setSelection] = useState<string>()
  const [state, setState] = useState<NoteGenerationState>()
  const [readError, setReadError] = useState("")
  const [reload, setReload] = useState(0)
  const [confirm, setConfirm] = useState<{ attempt: number; resume: boolean } | null>(null)
  const command = useDirectoryCommand()
  const onCompleted = useRef(completed)
  const seen = useRef(0)

  useEffect(() => { onCompleted.current = completed }, [completed])
  useEffect(() => {
    const controller = new AbortController()
    let timer: number | undefined
    async function read() {
      try {
        const result = await projectClient.noteGeneration(recording, controller.signal)
        if (controller.signal.aborted) return
        setState(result)
        setConfirm((current) => current && current.attempt === result.attempt && (!current.resume || result.can_resume) ? current : null)
        setReadError("")
        if (result.status === "queued") {
          timer = window.setTimeout(() => { void read() }, 1800)
        }
        if (result.status === "succeeded" && result.attempt > seen.current) {
          seen.current = result.attempt
          onCompleted.current()
        }
      } catch (error: unknown) {
        if (!controller.signal.aborted) setReadError(error instanceof Error ? error.message : "暂时无法读取生成进度。")
      }
    }
    void read()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [recording, reload])

  const locked = state?.can_resume || state?.status === "queued"
  const selected = (locked ? state?.template : selection ?? state?.template) ?? "general"
  const format = formats.find(item => item.id === selected) ?? formats[0]
  const template = format.id

  async function generate() {
    if (!confirm || !state?.can_generate || state.attempt !== confirm.attempt) return
    const { attempt, resume } = confirm
    const result = await command.run(`${attempt}-${resume}-${template}`, (key) => projectClient.generateNoteDrafts(recording, attempt, resume, key, template))
    if (result) {
      setState({ ...result, template })
      setSelection(undefined)
      setConfirm(null)
      setReload((value) => value + 1)
    }
  }

  const completedBatches = state?.completed_batches ?? 0
  const completedLabel = completedBatches > 0 ? `已完成 ${completedBatches} 批。` : ""

  if (!readError && (!state || (state.status === "idle" && state.configured && !state.can_generate))) return null

  return <div className="note-generator">
    {!readError && state?.can_generate && <div className="note-generator-controls">
      <div className="note-format">
        <label>
          整理格式
          <span>
            <select aria-label="整理格式" value={template} disabled={locked || !!confirm}
              onChange={event => setSelection(event.target.value)}>
              {formats.map(item => <option key={item.id} value={item.id}>{item.label}</option>)}
            </select>
            <ChevronDown size={14} aria-hidden="true" />
          </span>
        </label>
        <p>{format.hint}</p>
      </div>
      {(state.status !== "queued" || state.can_resume) && !confirm && <div className="capture-actions">
        <Button type="button" onClick={() => setConfirm({ attempt: state.attempt, resume: state.can_resume })}>
          <Sparkles size={16} aria-hidden="true" />
          {state.can_resume ? "继续生成 AI 草稿" : state.status === "idle" ? "生成 AI 草稿" : "重新生成 AI 草稿"}
        </Button>
        {state.status === "failed" && state.can_resume && <Button type="button" variant="outline" onClick={() => setConfirm({ attempt: state.attempt, resume: false })}>
          重新生成 AI 草稿
        </Button>}
      </div>}
    </div>}
    {readError ? <div className="capture-feedback" role="alert"><span>{readError}</span>
      <Button type="button" size="sm" variant="outline" onClick={() => setReload((value) => value + 1)}>重新读取生成进度</Button>
    </div> : state?.status === "queued" ? <p className="muted" role="status">
      {state.can_resume ? `生成已中断。${completedLabel}可以继续处理剩余批次。`
        : `${completedLabel}正在生成笔记草稿…`}
    </p>
      : state?.status === "failed" ? <p className="capture-feedback" role="alert">
        {state.failure_message ?? "生成笔记草稿失败。"}{state.can_resume && completedLabel}
      </p> : state?.status === "succeeded" ? <p className="muted" role="status">
        {state.count > 0 ? `已生成 ${state.count} 条草稿，请回听来源后确认。` : "本次未发现可新增的草稿。"}
      </p> : state && !state.configured ? <p className="muted">尚未配置录音整理模型。</p> : null}
    {confirm && <section className="directory-form" aria-label="确认模型生成">
      <p>{confirm.resume ? "将未完成批次的转录文本和已确认发言人姓名提交给已配置的模型。生成结果需要人工确认。" : "将本次录音的转录文本和已确认发言人姓名提交给已配置的模型。生成结果需要人工确认。"}</p>
      {command.error && <p className="capture-feedback" role="alert">{command.error}</p>}
      <div className="capture-actions">
        <Button type="button" disabled={command.busy} onClick={() => { void generate() }}>{confirm.resume ? "确认继续" : "确认生成"}</Button>
        <Button type="button" variant="outline" disabled={command.busy} onClick={() => setConfirm(null)}>取消</Button>
      </div>
    </section>}
  </div>
}
