import * as React from "react"

import { cn } from "../../lib/utils"

const Input = React.forwardRef<HTMLInputElement, React.ComponentProps<"input">>(
  ({ className, type, ...props }, ref) => {
    return (
      <input
        type={type}
        className={cn(
          "focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50",
          type === "checkbox"
            ? "shrink-0 accent-primary"
            : "flex h-9 w-full rounded-[10px] border border-input bg-card px-3 py-1 text-base transition-colors file:border-0 file:bg-card file:text-sm file:font-medium file:text-foreground placeholder:text-muted-foreground md:text-sm",
          className
        )}
        ref={ref}
        {...props}
      />
    )
  }
)
Input.displayName = "Input"

export { Input }
