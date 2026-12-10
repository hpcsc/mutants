import { readFileSync, symlinkSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { maxSource, maxTest } from '../fixtures'
import {
  git,
  goRepository,
  jestManifest,
  jestModules,
  jestRepository,
  runCli,
  runMutants,
  scratchDir,
  transpileOnlyTypeScriptConfig,
  verdicts,
  vitestManifest,
  vitestModules,
  vitestRepository,
  writeFiles,
} from '../testUtils'

const discount = `export function discount(total: number): number {
  if (total >= 100) {
    return 10
  }
  return 0
}
`

const discountTest = `import { expect, test } from 'vitest'
import { discount } from '../src/discount'

test('low', () => {
  expect(discount(50)).toBe(0)
})

test('edge', () => {
  expect(discount(100)).toBe(10)
})
`

const totals = `export function summarise(paid, owed) {
  return {
    paid: paid, // what the customer paid
    owed: owed,
  }
}
`

function totalsTest(paid: number, owed: number): string {
  return `import { expect, test } from 'vitest'
import { summarise } from '../src/totals.js'

test('summarise', () => {
  expect(summarise(${paid}, ${owed})).toEqual({ paid: ${paid}, owed: ${owed} })
})
`
}

const total = `export function total(items: number[]): number {
  let sum = 0
  for (const item of items) {
    sum += item
  }
  return sum
}
`

function totalTest(items: number[]): string {
  return `import { expect, test } from 'vitest'
import { total } from '../src/total'

test('total', () => {
  expect(total([${items.join(', ')}])).toBe(${items.reduce((a, b) => a + b, 0)})
})
`
}

describe('mutants run on TypeScript with vitest', { timeout: 240_000 }, () => {
  it('a swap of two properties lives when the test uses two equal values, and dies when they differ', async () => {
    const equal = vitestRepository()
    writeFiles(equal, { 'src/totals.js': totals, 'test/totals.test.ts': totalsTest(5, 5) })
    const different = vitestRepository()
    writeFiles(different, { 'src/totals.js': totals, 'test/totals.test.ts': totalsTest(5, 3) })

    const lives = await runMutants(equal, ['--base', 'HEAD', '--operators', 'NAMED_VALUE_SWAP'])
    const dies = await runMutants(different, ['--base', 'HEAD', '--operators', 'NAMED_VALUE_SWAP'])

    expect(lives.mutants.map((m) => m.status)).toEqual(['LIVED'])
    expect(dies.mutants.map((m) => m.status)).toEqual(['KILLED'])
  })

  it('in a branch that no test enters, BRANCH_IF is not covered', async () => {
    const dir = vitestRepository()
    writeFiles(dir, {
      'src/accounts.ts': "export function load(account: number): number {\n  if (account < 0) {\n    throw new Error('negative')\n  }\n  return account\n}\n",
      'test/accounts.test.ts': "import { expect, test } from 'vitest'\nimport { load } from '../src/accounts'\n\ntest('load', () => {\n  expect(load(1)).toBe(1)\n})\n",
    })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'BRANCH_IF'])

    expect(verdicts(mutants)).toEqual(["BRANCH_IF throw new Error('negative') NOT COVERED"])
  })

  it('stopping a loop after its first item lives when the test has one item, and dies when it has two', async () => {
    const one = vitestRepository()
    writeFiles(one, { 'src/total.ts': total, 'test/total.test.ts': totalTest([3]) })
    const two = vitestRepository()
    writeFiles(two, { 'src/total.ts': total, 'test/total.test.ts': totalTest([3, 4]) })

    const lives = await runMutants(one, ['--base', 'HEAD', '--operators', 'BREAK_AT_END'])
    const dies = await runMutants(two, ['--base', 'HEAD', '--operators', 'BREAK_AT_END'])

    expect(lives.mutants.map((m) => m.status)).toEqual(['LIVED'])
    expect(dies.mutants.map((m) => m.status)).toEqual(['KILLED'])
  })

  it('a proposal that does not parse is not viable, and rerun of it exits 1', async () => {
    const dir = vitestRepository()
    writeFiles(dir, {
      'src/discount.ts': discount,
      'test/discount.test.ts': discountTest,
      'bugs.jsonl': `${JSON.stringify({ file: 'src/discount.ts', old: 'return 10', new: 'return 10 +', bug: 'the discount does not parse' })}\n`,
    })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'none', '--proposals', 'bugs.jsonl'])
    const rerun = await runCli(dir, ['rerun', mutants[0].id])

    expect(mutants.map((m) => m.status)).toEqual(['NOT VIABLE'])
    expect(mutants[0].detail).toContain('Transform failed')
    expect(rerun.status).toBe(1)
  })

  it('an endless loop times out, and no process that a test of a mutant starts stays alive', async () => {
    const pids = join(scratchDir(), 'children.pid')
    const dir = vitestRepository()
    writeFiles(dir, {
      'src/count.ts': 'export function count(n: number): number {\n  let c = 0\n  let i = 0\n  while (i < n) {\n    c = c + 1\n    i += 1\n  }\n  return c\n}\n',
      'test/count.test.ts': `import { spawn } from 'node:child_process'
import { appendFileSync } from 'node:fs'
import { expect, test } from 'vitest'
import { count } from '../src/count'

test('count', () => {
  const child = spawn('sleep', ['120'])
  appendFileSync(process.env.E2E_PIDS as string, child.pid + '\\n')
  expect(count(3)).toBe(3)
})
`,
    })

    const result = await runCli(dir, ['run', '--format', 'json', '--base', 'HEAD', '--operators', 'INCREMENT_DECREMENT'], { E2E_PIDS: pids })

    expect(verdicts(JSON.parse(result.stdout).mutants)).toEqual(['INCREMENT_DECREMENT i += 1 TIMED OUT'])
    const children = readFileSync(pids, 'utf8').trim().split('\n').map(Number)
    expect(children.length).toBeGreaterThan(1)
    await expect.poll(() => children.filter(isAlive), { timeout: 10_000 }).toEqual([])
  })

  it('runs the mutants of an untracked file, and leaves git status as it was', async () => {
    const dir = vitestRepository()
    writeFiles(dir, { 'src/discount.ts': discount, 'test/discount.test.ts': discountTest })
    const before = git(dir, 'status', '--porcelain', '--ignored')

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY'])

    expect(verdicts(mutants)).toEqual(['CONDITIONALS_BOUNDARY total >= 100 KILLED'])
    expect(git(dir, 'status', '--porcelain', '--ignored')).toBe(before)
  })

  it('tests that fail with the real code stop the run with exit 2, and the message names the project', async () => {
    const dir = vitestRepository()
    writeFiles(dir, { 'src/discount.ts': discount, 'test/discount.test.ts': discountTest.replace('toBe(10)', 'toBe(11)') })

    const result = await runCli(dir, ['run', '--base', 'HEAD'])

    expect(result.status).toBe(2)
    expect(result.stderr).toContain('the tests of the vitest project in . fail with the real code')
  })

  it('runs the tests of the project of a file in its own folder, with the vitest of a folder above it', async () => {
    const dir = vitestRepository()
    writeFiles(dir, {
      'packages/shop/package.json': vitestManifest,
      'packages/shop/src/discount.ts': discount,
      'packages/shop/test/discount.test.ts': discountTest,
    })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY'])

    expect(mutants.map((m) => `${m.file} ${m.status}`)).toEqual(['packages/shop/src/discount.ts KILLED'])
  })

  it('runs the mutants of a JavaScript file and of a .tsx file', async () => {
    const dir = vitestRepository()
    writeFiles(dir, {
      'src/cents.js': 'export function cents(amount) {\n  return Math.round(amount * 100)\n}\n',
      'src/badge.tsx': `/** @jsxRuntime classic */
/** @jsx h */
export function h(tag: string, _props: unknown, ...children: unknown[]) {
  return { tag, children }
}

export function badge(count: number) {
  return <span>{count > 9 ? '9+' : String(count)}</span>
}
`,
      'test/both.test.ts': `import { expect, test } from 'vitest'
import { badge } from '../src/badge'
import { cents } from '../src/cents.js'

test('cents', () => {
  expect(cents(1.5)).toBe(150)
})

test('badge', () => {
  expect(badge(9).children).toEqual(['9'])
  expect(badge(10).children).toEqual(['9+'])
})
`,
    })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY,ARITHMETIC_BASE'])

    expect(mutants.map((m) => `${m.file} ${m.operator} ${m.original} ${m.status}`)).toEqual([
      'src/badge.tsx CONDITIONALS_BOUNDARY count > 9 KILLED',
      'src/cents.js ARITHMETIC_BASE amount * 100 KILLED',
    ])
  })

  it('makes no mutant in a console call or in a type', async () => {
    const dir = vitestRepository()
    writeFiles(dir, {
      'src/level.ts': "type Level = 1 | 2\n\nexport function level(n: Level): number {\n  console.log('level', n + 1)\n  return n + 3\n}\n",
      'test/level.test.ts': "import { expect, test } from 'vitest'\nimport { level } from '../src/level'\n\ntest('level', () => {\n  expect(level(1)).toBe(4)\n})\n",
    })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'INTEGER_INCREMENT'])

    expect(verdicts(mutants)).toEqual(['INTEGER_INCREMENT 3 KILLED'])
  })

  it('a typescript.framework that mutants does not run stops run and rerun with exit 2, and the message names the frameworks that it runs', async () => {
    const dir = vitestRepository({ '.mutants.yml': 'typescript:\n  framework: mocha\n' })
    writeFiles(dir, { 'src/discount.ts': discount, 'test/discount.test.ts': discountTest })

    const run = await runCli(dir, ['run', '--base', 'HEAD'])
    const rerun = await runCli(dir, ['rerun', 'src/discount.ts:discount:CONDITIONALS_BOUNDARY#1'])

    expect([run.status, rerun.status]).toEqual([2, 2])
    expect(run.stderr).toContain('typescript.framework is mocha, and mutants runs jest or vitest')
    expect(rerun.stderr).toContain('typescript.framework is mocha, and mutants runs jest or vitest')
  })

  it('rerun gives a TypeScript mutant the verdict of the run, and exits 10 when it lives', async () => {
    const dir = vitestRepository()
    writeFiles(dir, { 'src/discount.ts': discount, 'test/discount.test.ts': discountTest.replace('discount(100)', 'discount(150)') })
    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY'])

    const rerun = await runCli(dir, ['rerun', mutants[0].id])

    expect(verdicts(mutants)).toEqual(['CONDITIONALS_BOUNDARY total >= 100 LIVED'])
    expect(rerun.status).toBe(10)
    expect(rerun.stdout).toContain('LIVED: src/discount.ts:2 CONDITIONALS_BOUNDARY')
  })
})

const jestDiscountTest = `import { discount } from '../src/discount'

test('low', () => {
  expect(discount(50)).toBe(0)
})

test('edge', () => {
  expect(discount(100)).toBe(10)
})
`

// commonJSTotals is JavaScript that jest loads with no transform, because the ts-jest preset transforms only
// TypeScript.
const commonJSTotals = `function summarise(paid, owed) {
  return {
    paid: paid, // what the customer paid
    owed: owed,
  }
}

module.exports = { summarise }
`

function jestTotalsTest(paid: number, owed: number): string {
  return `import { summarise } from '../src/totals'

test('summarise', () => {
  expect(summarise(${paid}, ${owed})).toEqual({ paid: ${paid}, owed: ${owed} })
})
`
}

describe('mutants run on TypeScript with jest', { timeout: 240_000 }, () => {
  it('a swap of two properties lives when the test uses two equal values, and dies when they differ', async () => {
    const equal = jestRepository()
    writeFiles(equal, { 'src/totals.js': commonJSTotals, 'test/totals.test.ts': jestTotalsTest(5, 5) })
    const different = jestRepository()
    writeFiles(different, { 'src/totals.js': commonJSTotals, 'test/totals.test.ts': jestTotalsTest(5, 3) })

    const lives = await runMutants(equal, ['--base', 'HEAD', '--operators', 'NAMED_VALUE_SWAP'])
    const dies = await runMutants(different, ['--base', 'HEAD', '--operators', 'NAMED_VALUE_SWAP'])

    expect(lives.mutants.map((m) => m.status)).toEqual(['LIVED'])
    expect(dies.mutants.map((m) => m.status)).toEqual(['KILLED'])
  })

  it('in a branch that no test enters, BRANCH_IF is not covered', async () => {
    const dir = jestRepository()
    writeFiles(dir, {
      'src/accounts.ts': "export function load(account: number): number {\n  if (account < 0) {\n    throw new Error('negative')\n  }\n  return account\n}\n",
      'test/accounts.test.ts': "import { load } from '../src/accounts'\n\ntest('load', () => {\n  expect(load(1)).toBe(1)\n})\n",
    })

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'BRANCH_IF'])

    expect(verdicts(mutants)).toEqual(["BRANCH_IF throw new Error('negative') NOT COVERED"])
  })

  it('runs the mutants of an untracked file, and leaves git status as it was', async () => {
    const dir = jestRepository()
    writeFiles(dir, { 'src/discount.ts': discount, 'test/discount.test.ts': jestDiscountTest })
    const before = git(dir, 'status', '--porcelain', '--ignored')

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY'])

    expect(verdicts(mutants)).toEqual(['CONDITIONALS_BOUNDARY total >= 100 KILLED'])
    expect(git(dir, 'status', '--porcelain', '--ignored')).toBe(before)
  })

  it('tests that fail with the real code stop the run with exit 2, and the message names the project', async () => {
    const dir = jestRepository()
    writeFiles(dir, { 'src/discount.ts': discount, 'test/discount.test.ts': jestDiscountTest.replace('toBe(10)', 'toBe(11)') })

    const result = await runCli(dir, ['run', '--base', 'HEAD'])

    expect(result.status).toBe(2)
    expect(result.stderr).toContain('the tests of the jest project in . fail with the real code')
  })

  it('rerun gives a TypeScript mutant the verdict of the run, and exits 10 when it lives', async () => {
    const dir = jestRepository()
    writeFiles(dir, { 'src/discount.ts': discount, 'test/discount.test.ts': jestDiscountTest.replace('discount(100)', 'discount(150)') })
    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY'])

    const rerun = await runCli(dir, ['rerun', mutants[0].id])

    expect(verdicts(mutants)).toEqual(['CONDITIONALS_BOUNDARY total >= 100 LIVED'])
    expect(rerun.status).toBe(10)
    expect(rerun.stdout).toContain('LIVED: src/discount.ts:2 CONDITIONALS_BOUNDARY')
  })
})

describe('mutants run on a vitest project and a jest project', { timeout: 240_000 }, () => {
  it('gives the mutants of each project the verdict of its own tests in one run', async () => {
    const dir = vitestRepository({ 'package.json': '{"private": true}\n' })
    writeFiles(dir, {
      'web/package.json': vitestManifest,
      'web/src/discount.ts': discount,
      'web/test/discount.test.ts': discountTest,
      'api/package.json': jestManifest,
      'api/tsconfig.json': transpileOnlyTypeScriptConfig,
      'api/src/discount.ts': discount,
      'api/test/discount.test.ts': jestDiscountTest.replace('discount(100)', 'discount(150)'),
    })
    symlinkSync(jestModules(), join(dir, 'api', 'node_modules'))

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY'])

    expect(mutants.map((m) => `${m.file} ${m.status}`)).toEqual(['api/src/discount.ts LIVED', 'web/src/discount.ts KILLED'])
  })
})

describe('mutants run on Go and TypeScript', { timeout: 240_000 }, () => {
  it('runs the mutants of the Go files and of the TypeScript files in one run, and the Stryker report gives the language of each file', async () => {
    const dir = goRepository({ 'package.json': vitestManifest, '.gitignore': 'node_modules\n' })
    symlinkSync(vitestModules(), join(dir, 'node_modules'))
    writeFiles(dir, {
      'calc/calc.go': maxSource,
      'calc/calc_test.go': maxTest,
      'src/discount.ts': discount,
      'test/discount.test.ts': discountTest,
    })
    const stryker = join(scratchDir(), 'stryker.json')

    const { mutants } = await runMutants(dir, ['--base', 'HEAD', '--operators', 'CONDITIONALS_BOUNDARY', '--stryker', stryker])

    expect([...new Set(mutants.map((m) => m.file))]).toEqual(['calc/calc.go', 'src/discount.ts'])
    const languages = Object.entries(JSON.parse(readFileSync(stryker, 'utf8')).files).map(
      ([file, entry]) => `${file} ${(entry as { language: string }).language}`,
    )
    expect(languages).toEqual(['calc/calc.go go', 'src/discount.ts typescript'])
  })
})

function isAlive(pid: number): boolean {
  try {
    process.kill(pid, 0)
    return true
  } catch {
    return false
  }
}
