import { readFileSync, writeFileSync } from 'node:fs'
import { pathToFileURL } from 'node:url'

const tagPattern = /^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$/

function parseTag(tag) {
  const match = tagPattern.exec(tag)
  if (!match || tag.length > 129 || match[4]?.split('.').some((part) => /^0\d+$/.test(part))) return null
  return { core: match.slice(1, 4).map(BigInt), prerelease: Boolean(match[4]) }
}

function newer(first, second) {
  for (const [index, number] of first.entries()) {
    if (number !== second[index]) return number > second[index]
  }
  return false
}

export function releaseInfo(tag, changelog, publishedTags) {
  const parsed = parseTag(tag)
  if (!parsed) throw new Error(`Invalid release tag: ${tag}`)
  const version = tag.slice(1)
  const sections = changelog.replaceAll('\r\n', '\n').split(/^##\s+/m).slice(1)
  const matches = sections.filter((section) => {
    const heading = section.split('\n', 1)[0].trim().split(/\s+/, 1)[0]
    return [version, tag, `[${version}]`, `[${tag}]`].includes(heading)
  })
  const notes = matches[0]?.split('\n').slice(1).join('\n').trim()
  if (matches.length !== 1 || !notes || !notes.split('\n').some((line) => /^(?!\s*#)\s*\S/.test(line))) {
    throw new Error(`Expected exactly one nonempty CHANGELOG section for ${tag}`)
  }

  const higher = publishedTags.map(parseTag).filter((entry) => entry && !entry.prerelease && newer(entry.core, parsed.core))
  const tags = [version]
  const latest = !parsed.prerelease && higher.length === 0
  if (!parsed.prerelease && !higher.some((entry) => entry.core[0] === parsed.core[0] && entry.core[1] === parsed.core[1])) {
    tags.push(`${parsed.core[0]}.${parsed.core[1]}`)
  }
  if (latest) tags.push('latest')
  return { version, prerelease: parsed.prerelease, latest, tags, notes }
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [tag, changelogFile, publishedFile, notesFile] = process.argv.slice(2)
  const info = releaseInfo(tag, readFileSync(changelogFile, 'utf8'), readFileSync(publishedFile, 'utf8').trim().split(/\s+/))
  writeFileSync(notesFile, `${info.notes}\n`)
  console.log(`version=${info.version}\nprerelease=${info.prerelease}\nlatest=${info.latest}`)
  console.log(`tags=${info.tags.map((label) => `ghcr.io/mmyysnd/cinesail:${label}`).join(',')}`)
}
