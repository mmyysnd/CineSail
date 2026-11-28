import assert from 'node:assert/strict'
import test from 'node:test'
import { releaseInfo } from '../release-info.mjs'

const changelog = '## 未发布\n\n- Next\n\n## 1.2.10 - 2026-11-28\n\n### 新增\n\n- Stable\n\n## [v1.2.9-rc.1]\n\n- Preview\n'

test('the first or newest stable release gets both rolling tags', () => {
  for (const previous of [[], ['v1.2.9', 'v1.2.11-rc.1']]) {
    const info = releaseInfo('v1.2.10', changelog, previous)
    assert.deepEqual(info.tags, ['1.2.10', '1.2', 'latest'])
    assert.equal(info.latest, true)
    assert.equal(info.notes, '### 新增\n\n- Stable')
  }
})

test('backports never move a newer minor or latest tag backwards', () => {
  assert.deepEqual(releaseInfo('v1.2.10', changelog, ['v1.3.0']).tags, ['1.2.10', '1.2'])
  const info = releaseInfo('v1.2.10', changelog, ['v1.2.11'])
  assert.deepEqual(info.tags, ['1.2.10'])
  assert.equal(info.latest, false)
})

test('prereleases get only their exact version and skip adjacent notes', () => {
  const info = releaseInfo('v1.2.9-rc.1', changelog, [])
  assert.deepEqual(info.tags, ['1.2.9-rc.1'])
  assert.equal(info.prerelease, true)
  assert.equal(info.latest, false)
  assert.equal(info.notes, '- Preview')
})

test('invalid tags or missing, duplicate and empty version notes stop a release', () => {
  for (const tag of ['v', 'v01.2.10', 'v1.2.10+local', 'v1.2.9-rc.01', 'v1.2.10/path', 'v1.2.11']) {
    assert.throws(() => releaseInfo(tag, changelog, []))
  }
  for (const text of [changelog + changelog, '## 1.2.10\n\n### 修复\n\n', '## 1.2.10\n\n## 未发布\n- No']) {
    assert.throws(() => releaseInfo('v1.2.10', text, []))
  }
})
