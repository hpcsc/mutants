// mutants writes the import of the project config and the paths of the run above this text.
import { readFileSync, realpathSync } from 'node:fs'

const mutant = paths.original && {
  original: realpathSync(paths.original),
  source: readFileSync(paths.mutated, 'utf8'),
}

// vite gives each module the real path of its file, with a query after a ? for some modules.
const mutantPlugin = {
  name: 'mutants',
  enforce: 'pre',
  load(id) {
    if (mutant && id.split('?')[0] === mutant.original) {
      return mutant.source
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
      bail: mutant ? 1 : 0,
      fsModuleCache: false,
      reporters: ['default', 'json'],
      outputFile: { json: paths.testResultsFile },
      coverage: { ...test.coverage, enabled: false },
    },
  }
}
