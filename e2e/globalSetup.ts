import { execFileSync } from 'node:child_process'
import { existsSync, mkdirSync, renameSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join, resolve } from 'node:path'

const venvs: Record<string, string[]> = {
  E2E_PYTHON_VENV: ['pytest==9.1.1', 'coverage==7.16.2'],
  E2E_PYTHON_VENV_WITHOUT_COVERAGE: ['pytest==9.1.1'],
}

const npmInstalls: Record<string, string[]> = {
  E2E_VITEST_MODULES: ['vitest@5.1.2', '@vitest/coverage-v8@5.1.2'],
  E2E_JEST_MODULES: ['jest@30.5.2', 'ts-jest@29.4.15', 'typescript@5.9.3', '@types/jest@30.0.0'],
}

export default function setup(): void {
  for (const [name, packages] of Object.entries(venvs)) {
    process.env[name] ??= venv(packages)
  }
  for (const [name, packages] of Object.entries(npmInstalls)) {
    process.env[name] ??= nodeModules(packages)
  }
}

// nodeModules installs the packages one time in e2e/.npm-installs, and gives the node_modules that the TypeScript
// test repositories link to, so that a later run outside Docker needs no network.
function nodeModules(packages: string[]): string {
  const folder = resolve(import.meta.dirname, '.npm-installs', packages.join('-').replaceAll('/', '_').replaceAll('@', ''))
  if (existsSync(join(folder, 'node_modules'))) {
    return join(folder, 'node_modules')
  }
  mkdirSync(dirname(folder), { recursive: true })
  const temporary = `${folder}.${process.pid}`
  try {
    mkdirSync(temporary, { recursive: true })
    writeFileSync(join(temporary, 'package.json'), '{"private": true}\n')
    execFileSync('npm', ['install', '--no-audit', '--no-fund', '--loglevel=error', ...packages], { cwd: temporary })
    renameSync(temporary, folder)
  } finally {
    rmSync(temporary, { recursive: true, force: true })
  }
  return join(folder, 'node_modules')
}

// venv makes a venv with the packages one time in e2e/.venvs, so that a later run outside Docker needs no
// network.
function venv(packages: string[]): string {
  const folder = resolve(import.meta.dirname, '.venvs', packages.join('-'))
  if (existsSync(join(folder, 'bin', 'python'))) {
    return folder
  }
  mkdirSync(dirname(folder), { recursive: true })
  const temporary = `${folder}.${process.pid}`
  try {
    execFileSync('python3', ['-m', 'venv', temporary])
    execFileSync(join(temporary, 'bin', 'python'), ['-m', 'pip', 'install', '--quiet', ...packages])
    renameSync(temporary, folder)
  } finally {
    rmSync(temporary, { recursive: true, force: true })
  }
  return folder
}
