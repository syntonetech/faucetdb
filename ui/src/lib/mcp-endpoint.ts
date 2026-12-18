/** Public Streamable HTTP endpoint for the browser's current origin. */
export function publicMCPEndpoint(origin: string): string {
  return `${origin}/mcp`;
}
