/**
 * An rclone folder's address, as its form shows it: rclone://host:port/path, or
 * rclones://host:port/path for an instance answering over https://, made of the address of the
 * rclone instance and the path in the remote.
 */
export function rcloneParts(path: string): { instance: string; folder: string } {
  const address = /^rclone(s?):\/\//i.exec(path.trim())
  const rest = path.trim().slice(address === null ? 0 : address[0].length)
  const slash = rest.indexOf('/')
  const host = slash < 0 ? rest : rest.slice(0, slash)
  const scheme = address !== null && address[1] !== '' ? 'https' : 'http'
  return {
    instance: host === '' ? '' : `${scheme}://${host}`,
    folder: slash < 0 ? '' : rest.slice(slash),
  }
}

/** Whether an rclone instance's address is reached over https://. */
const overHTTPS = (instance: string) => /^(https|rclones):\/\//i.test(instance.trim())

/** The host and port of an rclone instance's address, without its scheme and path. */
const hostOf = (instance: string) =>
  instance
    .trim()
    .replace(/^[a-z][a-z0-9+.-]*:\/\//i, '')
    .replace(/\/.*$/, '')

/**
 * The address of an rclone folder, from the rclone instance's address and the path in the remote:
 * rclones:// for an instance reached over https://.
 */
export function rcloneAddress(instance: string, folder: string): string {
  const scheme = overHTTPS(instance) ? 'rclones' : 'rclone'
  return `${scheme}://${hostOf(instance)}/${folder.trim().replace(/^\/+/, '')}`
}

/** The ends of the local network's names, as the server reads them. */
const localSuffixes = ['.local', '.lan', '.home.arpa', '.internal', '.localhost']

/**
 * Whether a host is on the local network: a loopback, private or link-local address, localhost, a
 * name of one label, or one under localSuffixes.
 */
function onLocalNetwork(host: string): boolean {
  const ipv4 = /^(\d{1,3})\.(\d{1,3})\.\d{1,3}\.\d{1,3}$/.exec(host)
  if (ipv4 !== null) {
    const [a, b] = [Number(ipv4[1]), Number(ipv4[2])]
    return (
      a === 127 ||
      a === 10 ||
      (a === 172 && b >= 16 && b <= 31) ||
      (a === 192 && b === 168) ||
      (a === 169 && b === 254)
    )
  }
  if (host.includes(':'))
    return host === '::1' || /^(f[cd][0-9a-f]{2}|fe[89ab][0-9a-f]):/.test(host)
  return !host.includes('.') || localSuffixes.some((suffix) => host.endsWith(suffix))
}

/**
 * Whether rclone's user and password, and the files read, would cross other networks
 * unencrypted: an instance reached over http:// outside the local network.
 */
export function rcloneInClear(instance: string): boolean {
  const host = hostOf(instance)
  if (host === '' || overHTTPS(instance)) return false
  const bracketed = /^\[([^\]]*)\]/.exec(host)
  const name = (bracketed === null ? host.replace(/:\d*$/, '') : bracketed[1])
    .toLowerCase()
    .replace(/\.$/, '')
  return name !== '' && !onLocalNetwork(name)
}
