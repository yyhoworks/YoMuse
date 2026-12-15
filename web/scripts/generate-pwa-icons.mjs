import { mkdir, readFile, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import sharp from 'sharp'

const projectRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
const sourceSvgPath = path.join(projectRoot, 'public', 'logo.svg')
const sourceSymbolSvg = Buffer.from(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
  <rect x="13.75" y="18" width="6.5" height="28" rx="3.25" fill="#f5f5f7"/>
  <rect x="23.75" y="24" width="6.5" height="22" rx="3.25" fill="#94a3b8"/>
  <rect x="33.75" y="24" width="6.5" height="22" rx="3.25" fill="#34d399"/>
  <rect x="43.75" y="28" width="6.5" height="18" rx="3.25" fill="#38bdf8"/>
  <circle cx="47" cy="20.5" r="3.4" fill="#38bdf8"/>
</svg>`)
const lightSymbolSvg = Buffer.from(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">
  <rect x="13.75" y="18" width="6.5" height="28" rx="3.25" fill="#111318"/>
  <rect x="23.75" y="24" width="6.5" height="22" rx="3.25" fill="#64748b"/>
  <rect x="33.75" y="24" width="6.5" height="22" rx="3.25" fill="#10b981"/>
  <rect x="43.75" y="28" width="6.5" height="18" rx="3.25" fill="#0284c7"/>
  <circle cx="47" cy="20.5" r="3.4" fill="#0284c7"/>
</svg>`)

const DARK_BACKGROUND = '#0B0D11'
const LIGHT_BACKGROUND = '#F5F6F8'

async function createSquareIcon(svgBuf, size, markScale, appearance = 'dark') {
  const isLight = appearance === 'light'
  const background = isLight ? LIGHT_BACKGROUND : DARK_BACKGROUND
  const markSize = Math.round(size * markScale)
  const resizedMark = await sharp(isLight ? lightSymbolSvg : sourceSymbolSvg, { density: 300 })
    .resize(markSize, markSize, {
      background: { r: 0, g: 0, b: 0, alpha: 0 },
      fit: 'contain',
      kernel: sharp.kernel.lanczos3,
    })
    .png()
    .toBuffer()
  const offset = Math.round((size - markSize) / 2)

  return sharp({
    create: {
      width: size,
      height: size,
      channels: 4,
      background,
    },
  })
    .composite([{ input: resizedMark, left: offset, top: offset }])
    .flatten({ background })
    .removeAlpha()
    .png({ adaptiveFiltering: true, compressionLevel: 9 })
    .toBuffer()
}

async function createTransparentIcon(svgBuf, size, markScale = 0.94) {
  const markSize = Math.round(size * markScale)
  const resizedMark = await sharp(svgBuf, { density: 300 })
    .resize(markSize, markSize, {
      background: { r: 0, g: 0, b: 0, alpha: 0 },
      fit: 'contain',
      kernel: sharp.kernel.lanczos3,
    })
    .png()
    .toBuffer()
  const offset = Math.round((size - markSize) / 2)

  return sharp({
    create: {
      width: size,
      height: size,
      channels: 4,
      background: { r: 0, g: 0, b: 0, alpha: 0 },
    },
  })
    .composite([{ input: resizedMark, left: offset, top: offset }])
    .png({ adaptiveFiltering: true, compressionLevel: 9 })
    .toBuffer()
}

function createIco(entries) {
  const headerSize = 6
  const directoryEntrySize = 16
  const dataOffset = headerSize + entries.length * directoryEntrySize
  const header = Buffer.alloc(dataOffset)

  header.writeUInt16LE(0, 0)
  header.writeUInt16LE(1, 2)
  header.writeUInt16LE(entries.length, 4)

  let currentOffset = dataOffset
  entries.forEach(({ buffer, size }, index) => {
    const entryOffset = headerSize + index * directoryEntrySize
    header.writeUInt8(size === 256 ? 0 : size, entryOffset)
    header.writeUInt8(size === 256 ? 0 : size, entryOffset + 1)
    header.writeUInt8(0, entryOffset + 2)
    header.writeUInt8(0, entryOffset + 3)
    header.writeUInt16LE(1, entryOffset + 4)
    header.writeUInt16LE(32, entryOffset + 6)
    header.writeUInt32LE(buffer.length, entryOffset + 8)
    header.writeUInt32LE(currentOffset, entryOffset + 12)
    currentOffset += buffer.length
  })

  return Buffer.concat([header, ...entries.map(entry => entry.buffer)])
}

async function writeAsset(relativePath, buffer) {
  const outputPath = path.join(projectRoot, relativePath)
  await mkdir(path.dirname(outputPath), { recursive: true })
  await writeFile(outputPath, buffer)
}

const sourceSvg = await readFile(sourceSvgPath)
const transparentLogo = await createTransparentIcon(sourceSvg, 512)
const standardMaster = await createSquareIcon(sourceSvg, 1024, 0.78)

await Promise.all([
  writeAsset(path.join('public', 'icon.png'), standardMaster),
  writeAsset(path.join('public', 'logo.png'), transparentLogo),
  writeAsset(path.join('src', 'assets', 'images', 'logo.png'), transparentLogo),
  writeAsset(path.join('public', 'icon-black.png'), await createSquareIcon(sourceSvg, 512, 0.78)),
  writeAsset(path.join('public', 'icon-white.png'), await createSquareIcon(sourceSvg, 512, 0.78, 'light')),
  writeAsset(path.join('public', 'android-chrome-192x192.png'), await createSquareIcon(sourceSvg, 192, 0.78)),
  writeAsset(path.join('public', 'android-chrome-192x192_maskable.png'), await createSquareIcon(sourceSvg, 192, 0.64)),
  writeAsset(path.join('public', 'android-chrome-512x512.png'), await createSquareIcon(sourceSvg, 512, 0.78)),
  writeAsset(path.join('public', 'android-chrome-512x512_maskable.png'), await createSquareIcon(sourceSvg, 512, 0.64)),
  writeAsset(path.join('public', 'pwa-1024x1024.png'), standardMaster),
  writeAsset(path.join('public', 'pwa-1024x1024_maskable.png'), await createSquareIcon(sourceSvg, 1024, 0.64)),
  writeAsset(path.join('public', 'apple-touch-icon.png'), await createSquareIcon(sourceSvg, 180, 0.74)),
  writeAsset(path.join('public', 'apple-touch-icon-precomposed.png'), await createSquareIcon(sourceSvg, 180, 0.74)),
  writeAsset(path.join('public', 'apple-touch-icon-180x180.png'), await createSquareIcon(sourceSvg, 180, 0.74)),
  writeAsset(path.join('public', 'apple-touch-icon-167x167.png'), await createSquareIcon(sourceSvg, 167, 0.74)),
  writeAsset(path.join('public', 'apple-touch-icon-152x152.png'), await createSquareIcon(sourceSvg, 152, 0.74)),
  writeAsset(path.join('public', 'mstile-150x150.png'), await createSquareIcon(sourceSvg, 150, 0.68)),
])

const icoEntries = await Promise.all(
  [16, 32, 48, 64, 128, 256].map(async size => ({
    buffer: await createTransparentIcon(sourceSvg, size, size <= 32 ? 0.94 : 0.88),
    size,
  })),
)

await Promise.all([
  writeAsset(path.join('public', 'favicon-16x16.png'), icoEntries[0].buffer),
  writeAsset(path.join('public', 'favicon-32x32.png'), icoEntries[1].buffer),
  writeAsset(path.join('public', 'favicon.ico'), createIco(icoEntries)),
])

console.log('Generated YoMuse Swiss Columns icon assets for browsers, iOS, macOS, Android, Windows, and PWA installs')
