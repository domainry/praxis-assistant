import { useState, type ComponentProps } from "react"

import { Button } from "./button"
import { Input } from "./input"

type PasswordInputProps = Omit<ComponentProps<typeof Input>, "type"> & { label: string }

export function PasswordInput({ label, ...props }: PasswordInputProps) {
  const [visible, setVisible] = useState(false)
  return (
    <span className="password-field" data-control-composite>
      <Input {...props} type={visible ? "text" : "password"} />
      <Button type="button" variant="ghost" size="sm" aria-label={`${visible ? "隐藏" : "显示"}${label}`} aria-pressed={visible} onClick={() => setVisible((current) => !current)}>
        {visible ? "隐藏" : "显示"}
      </Button>
    </span>
  )
}
