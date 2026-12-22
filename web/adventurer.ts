import { createAvatar } from '@dicebear/core'
import { create as createAdventurer, meta as adventurerMeta, schema as adventurerSchema } from '@dicebear/adventurer'
import { sanitizeAvatarSVG } from './avatar.ts'

const adventurerStyle = { meta: adventurerMeta, schema: adventurerSchema, create: createAdventurer }
const avatarAttribution =
  'Avatar style: DiceBear Adventurer by Lisa Wischofsky, CC BY 4.0. https://www.dicebear.com/styles/adventurer/'
const adventurerBackgrounds = [
  'b6e3d0',
  'f7c89b',
  'fac6b8',
  'bfd8f1',
  'e1c8f0',
  'f3df9a',
  'c8d9b8',
  'f4b8ca',
]
const adventurerSkinColors = ['f2d3b1']

function batchSeed(seed: string, nonce: string, index: number) {
  return `${String(seed).trim().slice(0, 48)}::${nonce}::${index}`
}

function randomToken() {
  if (typeof crypto !== 'undefined' && crypto.randomUUID) return crypto.randomUUID()
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 12)}`
}

export function renderAdventurerAvatars(seeds: string[] = [], nonce = Date.now().toString(36)) {
  const avatars = []
  const seen = new Set()
  for (const [index, seed] of [...seeds].slice(0, 6).entries()) {
    if (typeof seed !== 'string' || !seed.trim()) continue
    const svg = createAvatar(adventurerStyle, {
      seed: batchSeed(seed, nonce, index),
      size: 160,
      backgroundColor: adventurerBackgrounds,
      skinColor: adventurerSkinColors,
      radius: 50,
    }).toString()
    const clean = sanitizeAvatarSVG(svg.replace('</svg>', `<desc>${avatarAttribution}</desc></svg>`))
    if (!clean || seen.has(clean)) continue
    seen.add(clean)
    avatars.push(clean)
  }
  return avatars
}

export function renderRandomAdventurerAvatars(name = '', count = 6) {
  const total = Math.min(Math.max(Number(count) || 6, 1), 6)
  const nonce = randomToken()
  const base = String(name || '').trim().slice(0, 24) || 'friend'
  const seeds = Array.from({ length: total }, (_, index) => `${base}-${nonce}-${index}`)
  return renderAdventurerAvatars(seeds, nonce)
}
