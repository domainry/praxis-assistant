import type { IdentitySession } from "../src/auth-client"

export function browserSession(origin: string, credential: {login_id: string; initial_password: string}): Promise<{
  session: IdentitySession
  cookies: Array<{name: string; value: string}>
}>
