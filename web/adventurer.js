import { createAvatar } from '@dicebear/core'
import { create as createAdventurer, meta as adventurerMeta, schema as adventurerSchema } from '@dicebear/adventurer'
import { sanitizeAvatarSVG } from './avatar.js'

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

function batchSeed(seed, nonce, index) {
  return `${String(seed).trim().slice(0, 48)}::${nonce}::${index}`
}

export function renderAdventurerAvatars(seeds = [], nonce = Date.now().toString(36)) {
  const avatars = []
  const seen = new Set()
  for (const [index, seed] of [...seeds].slice(0, 6).entries()) {
    if (typeof seed !== 'string' || !seed.trim()) continue
    const svg = createAvatar(adventurerStyle, {
      seed: batchSeed(seed, nonce, index),
      size: 160,
      backgroundColor: adventurerBackgrounds,
      radius: 50,
    }).toString()
    const clean = sanitizeAvatarSVG(svg.replace('</svg>', `<desc>${avatarAttribution}</desc></svg>`))
    if (!clean || seen.has(clean)) continue
    seen.add(clean)
    avatars.push(clean)
  }
  return avatars
}
