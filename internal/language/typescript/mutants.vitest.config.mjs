// mutants writes the import of the project config and the paths of the run above this text.

export default async (env) => {
  const config = (typeof project === 'function' ? await project(env) : await project) ?? {}
  const test = config.test ?? {}
  if (test.projects !== undefined || test.workspace !== undefined) {
    throw new Error('MUTANTS_WORKSPACE: mutants does not run a vitest config with more than one project')
  }
  return {
    ...config,
    cacheDir: paths.cacheFolder,
    test: {
      ...test,
      watch: false,
      update: false,
      passWithNoTests: true,
      maxWorkers: 1,
      fsModuleCache: false,
      reporters: ['default', 'json'],
      outputFile: { json: paths.testResultsFile },
      coverage: { ...test.coverage, enabled: false },
    },
  }
}
