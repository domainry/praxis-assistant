const shapes = {
  microphone: "M8.5 6a3.5 3.5 0 0 1 7 0v6a3.5 3.5 0 0 1-7 0z M5 11v1a7 7 0 0 0 14 0v-1 M12 19v3",
  upload: "M12 16V3m-5 5 5-5 5 5M4 14v5a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-5",
  audio: "M3 10v4m4.5-9v14M12 2v20m4.5-15v10M21 9v6",
  search: "M17.5 10.5a7 7 0 1 1-14 0 7 7 0 0 1 14 0z M16 16l5 5",
  arrow: "M20 12H4m7-7-7 7 7 7",
  close: "m6 6 12 12M18 6 6 18",
  down: "m6 9 6 6 6-6",
  right: "m9 6 6 6-6 6",
  more: "M4 12h.1M12 12h.1M20 12h.1",
  play: "M6 4v16l14-8Z",
  pause: "M6 5h3v14H6zM15 5h3v14h-3z",
  back: "M3 4v6h6M3 10a9 9 0 1 1 1.6 7",
  forward: "M21 4v6h-6m6 0a9 9 0 1 0-1.6 7",
  locate: "M20 12a8 8 0 1 1-16 0 8 8 0 0 1 16 0 M12 2v4m0 12v4M2 12h4m12 0h4 M14 12a2 2 0 1 1-4 0 2 2 0 0 1 4 0",
}

export function RecorderIcon({ name, size = 18 }: { name: keyof typeof shapes; size?: number }) {
  return <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" stroke="currentColor"
    strokeWidth={name === "more" ? 3.5 : 1.8} strokeLinecap="round" strokeLinejoin="round"
    fill={name === "play" || name === "pause" ? "currentColor" : "none"}><path d={shapes[name]} /></svg>
}
