// Web addresses, origins, and the match patterns of site access.

// The address of a web page, or null.
export function webURL(address: string | undefined): URL | null {
  if (!address || !URL.canParse(address)) return null;
  const url = new URL(address);
  return /^https?:$/.test(url.protocol) ? url : null;
}

// The match pattern of a web page's origin, or null.
export function pattern(address: string | undefined): string | null {
  const url = webURL(address);
  return url && `${url.protocol}//${url.host}/*`;
}

// Whether the person granted the site of a page. Access that only the click on
// the toolbar button gives does not count.
export async function granted(address: string | undefined): Promise<boolean> {
  const origin = pattern(address);
  return origin !== null && chrome.permissions.contains({ origins: [origin] }).catch(() => false);
}

// Scheme, host, and port of an origin or a match pattern.
const parts = (origin: string): (string | undefined)[] =>
  origin.match(/^(\*|https?):\/\/(\[[^\]]*\]|[^:/]*)(?::([0-9]+|\*))?/) ?? [];

// Whether a granted pattern covers some page of an account's origin, whose host
// may be *.domain and whose port may be *.
export function overlaps(origin: string, grant: string): boolean {
  const [, scheme, host, port] = parts(origin);
  const [, heldScheme, heldHost, heldPort] = parts(grant);
  if (heldScheme !== "*" && heldScheme !== scheme) return false;
  // A pattern without a port covers every port.
  if (port !== "*" && heldPort !== undefined && heldPort !== "*" && heldPort !== port) return false;
  if (heldHost === "*") return true;
  if (heldHost?.startsWith("*.")) return `.${host}`.endsWith(heldHost.slice(1));
  return host?.startsWith("*.") ? !!heldHost?.endsWith(host.slice(1)) : heldHost === host;
}
