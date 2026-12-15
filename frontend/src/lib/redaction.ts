export type RedactionOptions = {
  enabled: boolean
  /** Known participant names & aliases to replace consistently with [参会人A], [参会人B]... */
  personNames?: string[]
  /** User-supplied extra sensitive terms to mask as [已遮蔽] */
  customTerms?: string[]
  /** Mask phone numbers (default true when enabled) */
  maskPhones?: boolean
  /** Mask email addresses (default true when enabled) */
  maskEmails?: boolean
  /** Mask prices, quotes, and currency amounts (default true when enabled) */
  maskPrices?: boolean
}

export type RedactionResult = {
  text: string
  applied: boolean
  replacements: number
  pseudonymMap: Record<string, string>
}

const PSEUDONYM_LETTERS = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
}

function pseudonymForIndex(index: number): string {
  const letter = PSEUDONYM_LETTERS[index % PSEUDONYM_LETTERS.length]
  const cycle = Math.floor(index / PSEUDONYM_LETTERS.length)
  return cycle === 0 ? `[参会人${letter}]` : `[参会人${letter}${cycle + 1}]`
}

function deriveChineseAliases(name: string): string[] {
  const trimmed = name.trim()
  if (!/^[\u4e00-\u9fa5]{2,4}$/.test(trimmed)) return []
  const surname = trimmed[0]
  return [
    `小${surname}`,
    `老${surname}`,
    `大${surname}`,
    `${surname}总`,
    `${surname}经理`,
    `${surname}主任`,
    `${surname}老师`,
    `${surname}工`,
    `${surname}先生`,
    `${surname}女士`,
    `${surname}哥`,
    `${surname}姐`,
  ]
}

export function buildPseudonymMap(names: string[] = []): Record<string, string> {
  const map: Record<string, string> = {}
  const unique: string[] = []
  for (const raw of names) {
    const trimmed = raw.trim()
    if (!trimmed || /^说话人\s*\d+$/.test(trimmed) || /^Speaker\s*\d+$/i.test(trimmed)) continue
    if (!unique.some((existing) => existing.toLowerCase() === trimmed.toLowerCase())) {
      unique.push(trimmed)
    }
  }
  unique.forEach((name, idx) => {
    const pseudonym = pseudonymForIndex(idx)
    map[name] = pseudonym
    for (const alias of deriveChineseAliases(name)) {
      if (!(alias in map)) {
        map[alias] = pseudonym
      }
    }
  })
  return map
}

export function redactText(input: string, options: RedactionOptions, sharedPseudonyms?: Record<string, string>): RedactionResult {
  const pseudonymMap = sharedPseudonyms ? { ...sharedPseudonyms } : buildPseudonymMap(options.personNames)
  if (!options.enabled) {
    return { text: input, applied: false, replacements: 0, pseudonymMap }
  }

  let out = input
  let replacements = 0

  // 1. Replace emails first (so local-parts containing names don't partially leak)
  if (options.maskEmails !== false) {
    out = out.replace(/\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b/g, () => {
      replacements++
      return "[邮箱已遮蔽]"
    })
  }

  // 2. Replace phone numbers (CN 11-digit, JP/international +81/+86/dashed)
  if (options.maskPhones !== false) {
    out = out.replace(/(?:\+?\d{1,3}[-\s]?)?(?:\(?\d{2,4}\)?[-\s]?)?\d{3,4}[-\s]?\d{4}\b/g, (match) => {
      const digits = match.replace(/\D/g, "")
      if (digits.length < 7 || digits.length > 15) return match
      // Skip 4-digit years / ISO dates like 2026-12-15
      if (/^\d{4}[-/]\d{1,2}[-/]\d{1,2}$/.test(match.trim())) return match
      replacements++
      return "[电话已遮蔽]"
    })
  }

  // 3. Replace internal quotes / prices / currency amounts
  if (options.maskPrices !== false) {
    out = out.replace(
      /(?:(?:US\$|USD|RMB|CNY|JPY|EUR|¥|\$|€)\s*\d[\d,]*(?:\.\d+)?(?:\s*(?:万|千|k|K|M|美元|元|日元|欧元))?|\d[\d,]*(?:\.\d+)?\s*(?:美元|美金|人民币|日元|欧元|万元|千元|元\/(?:席位|人|月|年)|元|万|块|USD|RMB|CNY|JPY|EUR))/g,
      () => {
        replacements++
        return "[金额已遮蔽]"
      },
    )
  }

  // 4. Replace known person names & aliases consistently (longest first)
  const orderedNames = Object.keys(pseudonymMap).sort((a, b) => b.length - a.length)
  for (const name of orderedNames) {
    const alias = pseudonymMap[name]
    const re = new RegExp(escapeRegExp(name), "gi")
    out = out.replace(re, () => {
      replacements++
      return alias
    })
  }

  // 5. Replace user-supplied custom mask terms (longest first)
  const custom = (options.customTerms ?? []).map((t) => t.trim()).filter(Boolean).sort((a, b) => b.length - a.length)
  for (const term of custom) {
    const re = new RegExp(escapeRegExp(term), "gi")
    out = out.replace(re, () => {
      replacements++
      return "[已遮蔽]"
    })
  }

  return { text: out, applied: true, replacements, pseudonymMap }
}

export function sanitizeExportFilename(rawTitle: string, options: RedactionOptions, fallback: string): string {
  const processed = redactText(rawTitle || fallback, options).text
  const cleaned = processed
    .replace(/[\\/:*?"<>|]+/g, "-")
    .replace(/\s+/g, "-")
    .replace(/-+/g, "-")
    .replace(/^-|-$/g, "")
    .slice(0, 32)
  return cleaned || fallback
}
