// Draws the PWA icons (a white "N" on near-black) into public/icons.
// No dependencies: it writes PNG files by hand with node:zlib.
// Run only when the icon design changes: node scripts/gen-icons.mjs

import { mkdirSync, writeFileSync } from 'node:fs'
import { deflateSync } from 'node:zlib'

const BG = [0x17, 0x17, 0x17]
const FG = [0xff, 0xff, 0xff]

function crc32(buf) {
  let c
  let crc = ~0
  for (const byte of buf) {
    c = (crc ^ byte) & 0xff
    for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1
    crc = (crc >>> 8) ^ c
  }
  return ~crc >>> 0
}

function chunk(type, data) {
  const len = Buffer.alloc(4)
  len.writeUInt32BE(data.length)
  const body = Buffer.concat([Buffer.from(type), data])
  const crc = Buffer.alloc(4)
  crc.writeUInt32BE(crc32(body))
  return Buffer.concat([len, body, crc])
}

function png(size, pixel) {
  const raw = Buffer.alloc((size * 3 + 1) * size)
  for (let y = 0; y < size; y++) {
    raw[y * (size * 3 + 1)] = 0
    for (let x = 0; x < size; x++) {
      const [r, g, b] = pixel(x, y)
      const o = y * (size * 3 + 1) + 1 + x * 3
      raw[o] = r
      raw[o + 1] = g
      raw[o + 2] = b
    }
  }
  const ihdr = Buffer.alloc(13)
  ihdr.writeUInt32BE(size, 0)
  ihdr.writeUInt32BE(size, 4)
  ihdr[8] = 8 // bit depth
  ihdr[9] = 2 // RGB
  return Buffer.concat([
    Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]),
    chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw)),
    chunk('IEND', Buffer.alloc(0)),
  ])
}

// The "N" in a unit square: two bars and a diagonal.
function inN(u, v) {
  const w = 0.16 // bar width
  if (v < 0 || v > 1 || u < 0 || u > 1) return false
  if (u < w || u > 1 - w) return true
  // Diagonal from top-left to bottom-right, as wide as the bars.
  const centre = w + (1 - 2 * w) * v
  return Math.abs(u - centre) < w * 0.75
}

function icon(size, glyph) {
  const AA = 3
  return png(size, (x, y) => {
    let hit = 0
    for (let sy = 0; sy < AA; sy++) {
      for (let sx = 0; sx < AA; sx++) {
        const px = (x + (sx + 0.5) / AA) / size
        const py = (y + (sy + 0.5) / AA) / size
        if (inN((px - (1 - glyph) / 2) / glyph, (py - (1 - glyph) / 2) / glyph)) hit++
      }
    }
    const t = hit / (AA * AA)
    return BG.map((c, i) => Math.round(c + (FG[i] - c) * t))
  })
}

mkdirSync('public/icons', { recursive: true })
// "any" icons fill most of the square; the maskable one keeps the glyph inside
// the central 60% so a round or squircle mask never cuts it.
writeFileSync('public/icons/icon-192.png', icon(192, 0.5))
writeFileSync('public/icons/icon-512.png', icon(512, 0.5))
writeFileSync('public/icons/icon-maskable-512.png', icon(512, 0.4))
writeFileSync('public/icons/apple-touch-icon.png', icon(180, 0.5))
console.log('icons written')
