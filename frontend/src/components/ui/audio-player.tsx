import { useLayoutEffect, useRef, type RefObject } from "react"

export function AudioPlayer({ source, title, player, onTime, onReady, onError }: {
  source: string
  title: string
  player?: RefObject<HTMLAudioElement | null>
  onTime?: (milliseconds: number) => void
  onReady?: () => void
  onError?: (audio: HTMLAudioElement) => void
}) {
  const element = useRef<HTMLAudioElement>(null)
  useLayoutEffect(() => {
    const audio = element.current
    if (!audio) return
    if (player) player.current = audio
    audio.src = source
    return () => {
      if (player?.current === audio) player.current = null
      if (!audio.paused) audio.pause()
      audio.removeAttribute("src")
      audio.load()
    }
  }, [player, source])

  return <audio ref={element} className="recording-player" controls preload="metadata" aria-label={`${title}回放`}
    onTimeUpdate={(event) => onTime?.(event.currentTarget.currentTime * 1000)}
    onSeeking={(event) => onTime?.(event.currentTarget.currentTime * 1000)}
    onLoadedMetadata={onReady} onError={(event) => onError?.(event.currentTarget)} />
}
