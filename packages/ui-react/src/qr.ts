import qrcode from 'qrcode-generator';

const encoder = new TextEncoder();
let utf8Configured = false;

function configureUtf8() {
  if (utf8Configured) return;
  // qrcode-generator defaults to Latin-1; exported configs are UTF-8 text.
  qrcode.stringToBytes = (value: string) => Array.from(encoder.encode(value));
  utf8Configured = true;
}

export interface QrMatrix {
  /** Grid size including the quiet zone, in modules. */
  size: number;
  /** SVG path data for all dark modules. */
  path: string;
}

/**
 * Builds a QR matrix for UTF-8 text. Returns null when the value exceeds the
 * maximum QR capacity (2953 bytes at error-correction level L).
 */
export function encodeQr(value: string): QrMatrix | null {
  configureUtf8();
  const build = (level: 'M' | 'L') => {
    const qr = qrcode(0, level);
    qr.addData(value, 'Byte');
    qr.make();
    return qr;
  };
  let qr;
  try {
    qr = build('M');
  } catch {
    try {
      qr = build('L');
    } catch {
      return null;
    }
  }
  const count = qr.getModuleCount();
  const margin = 4;
  const size = count + margin * 2;
  let path = '';
  for (let row = 0; row < count; row += 1) {
    let runStart = -1;
    for (let col = 0; col <= count; col += 1) {
      const dark = col < count && qr.isDark(row, col);
      if (dark && runStart < 0) runStart = col;
      if (!dark && runStart >= 0) {
        const x = margin + runStart;
        const y = margin + row;
        const width = col - runStart;
        path += `M${x} ${y}h${width}v1h-${width}z`;
        runStart = -1;
      }
    }
  }
  return { size, path };
}
