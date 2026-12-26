/** Reports leave the server in a user's hands. Build from a small set of
 * known values. A raw error, stack, address or user agent can contain secrets. */
export function releaseNumber(version?: string) {
  return typeof version === 'string' && /^v?\d{1,5}\.\d{1,5}\.\d{1,5}(?:-dev)?$/.test(version)
    ? version
    : 'unknown'
}

/** A missing time is distinct from a measured zero. */
export function measurement(value: unknown) {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : null
}

export function pageReport(
  version: string | undefined,
  error: unknown,
  update: boolean,
  status?: number,
) {
  const kind = update
    ? 'update'
    : status !== undefined && Number.isInteger(status) && status >= 400 && status < 600
      ? 'http-' + status
      : error instanceof TypeError
        ? 'type'
        : error instanceof RangeError
          ? 'range'
          : error instanceof SyntaxError
            ? 'syntax'
            : 'unknown'
  return JSON.stringify({ polyfin: releaseNumber(version), area: 'admin', error: kind }, null, 2)
}
