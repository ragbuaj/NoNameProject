// License gate for npm dependencies (ADR-0013).
//
// Runtime dependencies end up in the shipped bundle, so they must use a
// license from RUNTIME_ALLOWED. Dev dependencies (build and test tools) are not
// shipped, so they get a slightly wider list, but copyleft (GPL family) is
// refused everywhere.
//
// Usage: npm run licenses

import { execFileSync } from 'node:child_process'

// Pinned so a new checker release cannot silently change the result.
const CHECKER = 'license-checker-rseidelsohn@5.0.1'

const RUNTIME_ALLOWED = ['MIT', 'Apache-2.0', 'BSD-2-Clause', 'BSD-3-Clause', 'ISC', '0BSD', 'PostgreSQL', 'MPL-2.0']

const DEV_ALLOWED = [...RUNTIME_ALLOWED, 'BlueOak-1.0.0', 'CC0-1.0', 'CC-BY-4.0', 'Python-2.0', 'Unlicense']

const COPYLEFT = /\b(A|L)?GPL\b|\bSSPL\b|\bEUPL\b/i

function scan(production) {
  const args = ['--yes', CHECKER, '--json', '--excludePrivatePackages', production ? '--production' : '--development']
  const out = execFileSync('npx', args, { encoding: 'utf8', shell: process.platform === 'win32', maxBuffer: 64 << 20 })
  return JSON.parse(out)
}

// "(MIT OR Apache-2.0)" passes if any option is allowed; "(MIT AND X)" needs all.
function isAllowed(expr, allowed) {
  const clean = expr.replace(/[()*]/g, '').trim()
  if (/\sOR\s/i.test(clean)) return clean.split(/\s+OR\s+/i).some((part) => isAllowed(part, allowed))
  if (/\sAND\s/i.test(clean)) return clean.split(/\s+AND\s+/i).every((part) => isAllowed(part, allowed))
  return allowed.includes(clean)
}

function check(label, packages, allowed) {
  const problems = []
  for (const [name, info] of Object.entries(packages)) {
    const licenses = [info.licenses ?? 'UNKNOWN'].flat().join(' OR ')
    if (COPYLEFT.test(licenses) && !isAllowed(licenses, allowed)) {
      problems.push(`${name}: ${licenses} (copyleft, refused)`)
    } else if (!isAllowed(licenses, allowed)) {
      problems.push(`${name}: ${licenses} (not on the allow list)`)
    }
  }
  console.log(`${label}: ${Object.keys(packages).length} packages checked, ${problems.length} problem(s)`)
  for (const p of problems) console.error(`  - ${p}`)
  return problems.length
}

const failures =
  check('runtime dependencies', scan(true), RUNTIME_ALLOWED) + check('dev dependencies', scan(false), DEV_ALLOWED)

if (failures > 0) {
  console.error('\nLicense check failed. See docs/adr/0013-kebijakan-lisensi-dependency.md.')
  process.exit(1)
}
console.log('License check passed.')
