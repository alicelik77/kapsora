/** Same technical rule key as internal/pricing/criterion.go. */
export async function surgicalRuleCode(
  systemId: string,
  version: string,
  code: string,
): Promise<string> {
  const input = new TextEncoder().encode(`${systemId.toLowerCase()}\0${version}\0${code}`);
  const digest = new Uint8Array(await crypto.subtle.digest('SHA-256', input));
  return `SC_${Array.from(digest.slice(0, 16), (byte) => byte.toString(16).padStart(2, '0').toUpperCase()).join('')}`;
}
