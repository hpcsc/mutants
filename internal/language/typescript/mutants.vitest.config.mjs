// mutants writes the import of the project config, the paths of the run, its overlay and its coverage above this
// text.
import { readFileSync, realpathSync } from 'node:fs'
import path from 'node:path'

const originalPath = overlay && realpathSync(overlay.originalPath)
const mutatedSource = overlay && readFileSync(overlay.mutatedPath, 'utf8')

// vite gives each module the real path of its file, with a query after a ? for some modules.
const mutantPlugin = {
  name: 'mutants',
  enforce: 'pre',
  load(id) {
    if (overlay && id.split('?')[0] === originalPath) {
      return mutatedSource
    }
  },
}

function globOf(root, realFile) {
  return path
    .relative(realpathSync(root), realFile)
    .split(path.sep)
    .join('/')
    .replace(/[\[\]{}()*?!+@]/g, '\\$&')
}

export default async (env) => {
  const config = (typeof projectConfig === 'function' ? await projectConfig(env) : await projectConfig) ?? {}
  const test = config.test ?? {}
  if (test.projects !== undefined || test.workspace !== undefined) {
    throw new Error('MUTANTS_WORKSPACE: mutants does not run a vitest config with more than one project')
  }
  return {
    ...config,
    cacheDir: paths.cacheFolder,
    plugins: [mutantPlugin, ...(config.plugins ?? [])],
    test: {
      ...test,
      watch: false,
      update: false,
      passWithNoTests: true,
      maxWorkers: 1,
      bail: overlay ? 1 : 0,
      fsModuleCache: false,
      reporters: ['default', 'json'],
      outputFile: { json: paths.testResultsFile },
      coverage: coverage
        ? {
            ...test.coverage,
            enabled: true,
            provider: coverage.provider,
            reporter: ['json'],
            reportsDirectory: paths.coverageFolder,
            include: coverage.changed.map((file) => globOf(path.resolve(test.root || config.root || ''), file)),
            exclude: [],
            allowExternal: true,
            thresholds: {},
          }
        : { ...test.coverage, enabled: false },
    },
  }
}
