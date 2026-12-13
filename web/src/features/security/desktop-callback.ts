export function desktopCallback(request: string, code?: string): URL | null {
  const match =
    /^[A-Za-z0-9_-]{43}\.([A-Za-z0-9_-]{43})\.([1-9]\d{3,4})\.(macOS|Windows)$/.exec(
      request
    )
  if (!match || Number(match[2]) < 1024 || Number(match[2]) > 65535) return null
  const url = new URL(`http://127.0.0.1:${match[2]}/aiproxy/callback`)
  url.searchParams.set('state', match[1])
  if (code) url.searchParams.set('code', code)
  else url.searchParams.set('error', 'cancelled')
  return url
}
