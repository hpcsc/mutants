import { type ChildProcess, execFileSync, spawn } from 'node:child_process'
import { mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { dirname, join, resolve } from 'node:path'
import type { Session } from 'tuistory'
import { onTestFinished } from 'vitest'

export function getExecutablePath(): string {
  const executablePath = process.env.EXECUTABLE
  if (!executablePath) {
    throw new Error('EXECUTABLE environment variable is required. Set it to the path of the mutants binary.')
  }
  return resolve(executablePath)
}

export function buildTag(): string {
  const tag = process.env.BUILD_TAG
  if (!tag) {
    throw new Error('BUILD_TAG environment variable is required. Set it to the tag the mutants binary was built with.')
  }
  return tag
}

export function scratchDir(): string {
  const dir = mkdtempSync(join(tmpdir(), 'mutants-e2e-'))
  onTestFinished(() => rmSync(dir, { recursive: true, force: true }))
  return dir
}

function withoutDeveloperSettings(env: Record<string, string> = {}): NodeJS.ProcessEnv {
  const inherited = { ...process.env }
  delete inherited.GOFLAGS
  delete inherited.GOWORK
  return { ...inherited, GIT_CONFIG_GLOBAL: '/dev/null', GIT_CONFIG_NOSYSTEM: '1', ...env }
}

export interface Result {
  stdout: string
  stderr: string
  status: number | null
}

export function startCli(
  cwd: string,
  args: string[] = [],
  env: Record<string, string> = {},
  executable = getExecutablePath(),
): { child: ChildProcess; result: Promise<Result> } {
  const child = spawn(executable, args, { cwd, env: withoutDeveloperSettings(env) })
  const result = new Promise<Result>((done, fail) => {
    let stdout = ''
    let stderr = ''
    child.stdout.on('data', (chunk) => (stdout += chunk))
    child.stderr.on('data', (chunk) => (stderr += chunk))
    child.on('error', fail)
    child.on('close', (status) => done({ stdout, stderr, status }))
  })
  return { child, result }
}

export function runCli(
  cwd: string,
  args: string[] = [],
  env: Record<string, string> = {},
  executable = getExecutablePath(),
): Promise<Result> {
  return startCli(cwd, args, env, executable).result
}

export async function openCli(cwd: string, args: string[] = [], env: Record<string, string> = {}): Promise<Session> {
  const { launchTerminal } = await import('tuistory')
  const assignments = Object.entries(env)
    .map(([name, value]) => `${name}='${value.replaceAll("'", `'\\''`)}'`)
    .join(' ')
  const session = await launchTerminal({
    command: 'sh',
    // \e[20l turns off the new line mode of the emulator, because a real terminal does not use that mode
    args: ['-c', `printf '\\033[20l'; ${assignments} "${getExecutablePath()}" ${args.join(' ')}; echo "EXIT:$?"`],
    cwd,
    cols: 160,
    rows: 40,
  })
  onTestFinished(() => session.close())
  return session
}

export function git(dir: string, ...args: string[]): string {
  return execFileSync('git', args, { cwd: dir, encoding: 'utf8', env: withoutDeveloperSettings() }).trim()
}

export function writeFiles(dir: string, files: Record<string, string>): void {
  for (const [name, content] of Object.entries(files)) {
    mkdirSync(dirname(join(dir, name)), { recursive: true })
    writeFileSync(join(dir, name), content)
  }
}

export function goRepository(files: Record<string, string> = {}, dir = scratchDir()): string {
  mkdirSync(dir, { recursive: true })
  git(dir, 'init', '--quiet', '--initial-branch=main')
  git(dir, 'config', 'user.email', 'e2e@example.com')
  git(dir, 'config', 'user.name', 'e2e')
  git(dir, 'config', 'commit.gpgsign', 'false')
  writeFiles(dir, { 'go.mod': 'module example.com/fixture\n\ngo 1.22\n', ...files })
  git(dir, 'add', '--all')
  git(dir, 'commit', '--quiet', '--message', 'start')
  return dir
}

export function pythonRepository(files: Record<string, string> = {}, venv = pythonVenv()): string {
  const dir = scratchDir()
  git(dir, 'init', '--quiet', '--initial-branch=main')
  git(dir, 'config', 'user.email', 'e2e@example.com')
  git(dir, 'config', 'user.name', 'e2e')
  git(dir, 'config', 'commit.gpgsign', 'false')
  writeFiles(dir, { 'pyproject.toml': pyproject, '.gitignore': '.venv\n', ...files })
  git(dir, 'add', '--all')
  git(dir, 'commit', '--quiet', '--message', 'start')
  symlinkSync(venv, join(dir, '.venv'))
  return dir
}

export const pyproject = '[tool.pytest.ini_options]\npythonpath = ["."]\n'

export function elixirRepository(files: Record<string, string> = {}, dir = scratchDir()): string {
  mkdirSync(dir, { recursive: true })
  git(dir, 'init', '--quiet', '--initial-branch=main')
  git(dir, 'config', 'user.email', 'e2e@example.com')
  git(dir, 'config', 'user.name', 'e2e')
  git(dir, 'config', 'commit.gpgsign', 'false')
  writeFiles(dir, { 'mix.exs': mixProject, '.gitignore': '/_build/\n', 'test/test_helper.exs': 'ExUnit.start()\n', ...files })
  git(dir, 'add', '--all')
  git(dir, 'commit', '--quiet', '--message', 'start')
  return dir
}

export const mixProject = 'defmodule Shop.MixProject do\n  use Mix.Project\n\n  def project, do: [app: :shop, version: "0.1.0", deps: []]\nend\n'

export const vitestManifest = '{"private": true, "type": "module", "devDependencies": {"vitest": "5.1.2", "@vitest/coverage-v8": "5.1.2"}}\n'

export const jestManifest = '{"private": true, "devDependencies": {"jest": "30.5.2"}, "jest": {"preset": "ts-jest"}}\n'

export const transpileOnlyTypeScriptConfig = '{"compilerOptions": {"esModuleInterop": true, "isolatedModules": true}}\n'

export function vitestRepository(files: Record<string, string> = {}, dir = scratchDir()): string {
  return nodeRepository(vitestModules(), { 'package.json': vitestManifest, ...files }, dir)
}

export function jestRepository(files: Record<string, string> = {}, dir = scratchDir()): string {
  return nodeRepository(jestModules(), { 'package.json': jestManifest, 'tsconfig.json': transpileOnlyTypeScriptConfig, ...files }, dir)
}

function nodeRepository(modules: string, files: Record<string, string>, dir: string): string {
  mkdirSync(dir, { recursive: true })
  git(dir, 'init', '--quiet', '--initial-branch=main')
  git(dir, 'config', 'user.email', 'e2e@example.com')
  git(dir, 'config', 'user.name', 'e2e')
  git(dir, 'config', 'commit.gpgsign', 'false')
  writeFiles(dir, { '.gitignore': 'node_modules\n', ...files })
  git(dir, 'add', '--all')
  git(dir, 'commit', '--quiet', '--message', 'start')
  symlinkSync(modules, join(dir, 'node_modules'))
  return dir
}

export function vitestModules(): string {
  const modules = process.env.E2E_VITEST_MODULES
  if (!modules) {
    throw new Error('E2E_VITEST_MODULES environment variable is required. globalSetup.ts sets it.')
  }
  return modules
}

export function jestModules(): string {
  const modules = process.env.E2E_JEST_MODULES
  if (!modules) {
    throw new Error('E2E_JEST_MODULES environment variable is required. globalSetup.ts sets it.')
  }
  return modules
}

export function pythonVenv(coverage = true): string {
  const name = coverage ? 'E2E_PYTHON_VENV' : 'E2E_PYTHON_VENV_WITHOUT_COVERAGE'
  const venv = process.env[name]
  if (!venv) {
    throw new Error(`${name} environment variable is required. globalSetup.ts sets it.`)
  }
  return venv
}

export interface ReportedMutant {
  id: string
  file: string
  line: number
  column: number
  operator: string
  status: string
  original: string
  replacement: string
  bug?: string
  refs?: string[]
  detail?: string
  inside?: string
}

export async function runMutants(dir: string, args: string[]): Promise<{ result: Result; mutants: ReportedMutant[] }> {
  const result = await runCli(dir, ['run', '--format', 'json', ...args])
  if (result.stdout.trim() === '') {
    throw new Error(`mutants run printed no report, and exited ${result.status}:\n${result.stderr}`)
  }
  return { result, mutants: JSON.parse(result.stdout).mutants }
}

export function verdicts(mutants: ReportedMutant[]): string[] {
  return mutants.map((m) => `${m.operator} ${m.original} ${m.status}`)
}
