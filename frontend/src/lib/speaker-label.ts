export function speakerLabel(label?: string) {
  if (!label) return "未知说话人"
  return label.startsWith("m_") ? "手动说话人" : `说话人 ${Number(label) + 1}`
}
