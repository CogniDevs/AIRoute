export type IpMode = 'v4' | 'v6' | 'host';

/**
 * Formats an IPv4 input string cleanly on typing or pasting:
 * - strips non-digit/non-dot chars (also strips optional :port suffix if pasted)
 * - auto-inserts '.' when typing a 4th digit or when an octet exceeds 255 (unless deleting)
 * - clamps each octet to 0..255 and limits to 4 octets
 */
export function formatIPv4Input(raw: string, prev: string): string {
  // Strip optional :port on paste (e.g. "127.0.0.1:8080")
  const withoutPort = raw.trim().replace(/^(\d{1,3}(?:\.\d{1,3}){3}):\d+$/, '$1');
  const isDeleting = withoutPort.length < prev.length;

  let cleaned = withoutPort.replace(/[^0-9.]/g, '');
  // Collapse consecutive dots
  cleaned = cleaned.replace(/\.{2,}/g, '.');
  if (cleaned.startsWith('.')) {
    cleaned = cleaned.slice(1);
  }

  const rawParts = cleaned.split('.');
  const out: string[] = [];

  for (let i = 0; i < rawParts.length && out.length < 4; i++) {
    let seg = rawParts[i];
    if (seg === '') {
      if (i === rawParts.length - 1 && out.length < 4) {
        out.push('');
      }
      continue;
    }

    if (!isDeleting && out.length < 3) {
      while (seg.length > 3 && out.length < 3) {
        const chunk = seg.slice(0, 3);
        const num = Number(chunk);
        if (num > 255) {
          out.push(seg.slice(0, 2));
          seg = seg.slice(2);
        } else {
          out.push(chunk);
          seg = seg.slice(3);
        }
      }
      if (seg.length === 3 && Number(seg) > 255 && out.length < 3) {
        out.push(seg.slice(0, 2));
        seg = seg.slice(2);
      }
    } else if (seg.length > 3) {
      seg = seg.slice(0, 3);
    }

    if (Number(seg) > 255) {
      seg = '255';
    }
    out.push(seg);
  }

  return out.slice(0, 4).join('.');
}

export function formatIPv6Input(raw: string, prev = ''): string {
  let cleaned = raw.trim().replace(/^\[|\]$/g, '');
  // Strip trailing ]:port if pasted like [::1]:8080
  cleaned = cleaned.replace(/\]:\d+$/, '');
  const isDeleting = cleaned.length < prev.length;

  cleaned = cleaned.replace(/[^0-9a-fA-F:]/g, '');
  // Collapse more than two consecutive colons into '::'
  cleaned = cleaned.replace(/:{3,}/g, '::');

  const hasDouble = cleaned.includes('::');
  const rawGroups = cleaned.split(':');
  const out: string[] = [];
  let usedDouble = false;

  for (let i = 0; i < rawGroups.length && out.length < 8; i++) {
    let g = rawGroups[i];
    if (g === '') {
      if (hasDouble && !usedDouble) {
        out.push('');
        usedDouble = true;
      } else if (i === rawGroups.length - 1 && out.length > 0 && out.length < 8) {
        out.push('');
      }
      continue;
    }

    if (!isDeleting && !hasDouble) {
      while (g.length > 4 && out.length < 7) {
        out.push(g.slice(0, 4));
        g = g.slice(4);
      }
    }
    out.push(g.slice(0, 4));
  }

  return out.slice(0, 8).join(':').slice(0, 39);
}

export function isValidIPv4(val: string): boolean {
  const parts = val.trim().split('.');
  if (parts.length !== 4) return false;
  return parts.every((p) => /^\d{1,3}$/.test(p) && Number(p) >= 0 && Number(p) <= 255);
}

export function isValidIPv6(val: string): boolean {
  const s = val.trim();
  if (!s || !s.includes(':')) return false;
  if ((s.match(/::/g) || []).length > 1) return false;
  const groups = s.split(':');
  if (s.includes('::')) {
    return groups.length <= 8 && groups.every((g) => g === '' || /^[0-9a-fA-F]{1,4}$/.test(g));
  }
  return groups.length === 8 && groups.every((g) => /^[0-9a-fA-F]{1,4}$/.test(g));
}

export function isValidGatewayAddress(val: string, mode: 'v4' | 'v6'): boolean {
  return mode === 'v4' ? isValidIPv4(val) : isValidIPv6(val);
}

export function clampPort(raw: string): string {
  const digits = raw.replace(/\D/g, '').slice(0, 5);
  if (!digits) return '';
  const n = Number(digits);
  if (n > 65535) return '65535';
  return digits;
}
