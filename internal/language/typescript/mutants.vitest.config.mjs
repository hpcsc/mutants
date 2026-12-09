// mutants writes the import of the project config, the paths of the run, its mutated file and its coverage above
// this text.
import { readFileSync, realpathSync } from 'node:fs'

const originalPath = mutatedFile && realpathSync(mutatedFile.originalPath)
const mutatedSource = mutatedFile && readFileSync(mutatedFile.mutatedPath, 'utf8')

// vite gives each module the real path of its file, with a query after a ? for some modules.
const mutantPlugin = {
  name: 'mutants',
  enforce: 'pre',
  load(id) {
    if (mutatedFile && id.split('?')[0] === originalPath) {
      return mutatedSource
    }
  },
}

export default async (env) => {
  const config = (typeof project === 'function' ? await project(env) : await project) ?? {}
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
      bail: mutatedFile ? 1 : 0,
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
            include: coverage.include,
            exclude: [],
            thresholds: {},
          }
        : { ...test.coverage, enabled: false },
    },
  }
}
