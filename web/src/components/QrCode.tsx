import { useMemo } from 'react'
import { qrPath } from '../lib/qr'

/**
 * `text` as a QR code on a white card, whole modules so it stays crisp.
 * `size` is its width in pixels, more for a text long enough to need it: a
 * phone's camera can't tell modules under 3 pixels apart.
 */
export function QrCode({ text, label, size = 112 }: { text: string; label: string; size?: number }) {
  const qr = useMemo(() => qrPath(text), [text])
  if (!qr) return null
  return (
    <div className="max-w-full shrink-0 rounded-[10px] bg-white p-3">
      <svg viewBox={`0 0 ${qr.size} ${qr.size}`} width={Math.max(size, qr.size * 3)} shapeRendering="crispEdges" role="img" aria-label={label} className="block h-auto max-w-full">
        <path d={qr.path} className="fill-ground" />
      </svg>
    </div>
  )
}
